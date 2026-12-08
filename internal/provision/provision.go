package provision

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"leaflet/internal/guard"
	"leaflet/internal/supabaseapi"
	"leaflet/locales"
	"leaflet/supabase"
)

const FirstMigration = "20261025000000"

const DefaultProjectName = "Leaflet"

var ProjectName = DefaultProjectName

const DevProjectName = "Leaflet-dev"

func ownName(name string) bool {
	if ProjectName == DevProjectName {
		return IsLeafletName(name)
	}
	_, dev := strings.CutPrefix(name, DevProjectName)
	return !dev
}

var Functions = []string{"account"}

var Retired = []string{"agent", "providers", "stt"}

const FunctionsVersion = 22

const hashSecret = "LEAFLET_FUNCTIONS_"

func hashName(version int, hash string) string {
	return fmt.Sprintf("%sV%d_%s", hashSecret, version, strings.ToUpper(hash[:16]))
}

var hashNameRe = regexp.MustCompile(`^` + hashSecret + `(?:V(\d+)_)?[0-9A-F]{16}$`)

func deployedVersion(secrets []supabaseapi.Secret) (version int, found bool) {
	for _, s := range secrets {
		m := hashNameRe.FindStringSubmatch(s.Name)
		if m == nil {
			continue
		}
		found = true
		if n, err := strconv.Atoi(m[1]); err == nil && n > version {
			version = n
		}
	}
	return version, found
}

// needsDeploy reports whether the functions the secrets mark as deployed
// are to be replaced by this build's, whose marker is name: only older
// ones are, and for a development build those of its version too, unless
// they are its own.
func needsDeploy(secrets []supabaseapi.Secret, name string) bool {
	switch theirs, found := deployedVersion(secrets); {
	case !found || theirs < FunctionsVersion:
		return true
	case theirs == FunctionsVersion:
		return ProjectName == DevProjectName && !slices.ContainsFunc(secrets, func(s supabaseapi.Secret) bool { return s.Name == name })
	}
	return false
}

const uploadLimit = 500 << 20

type Migration struct {
	Version, Name, SQL string
}

var migrationRe = regexp.MustCompile(`^(\d{14})_([a-z0-9_]+)\.sql$`)

func Migrations() ([]Migration, error) {
	entries, err := fs.ReadDir(supabase.Backend, "migrations")
	if err != nil {
		return nil, err
	}
	var out []Migration
	for _, e := range entries {
		m := migrationRe.FindStringSubmatch(e.Name())
		if m == nil {
			return nil, fmt.Errorf("migration %s is not named version_name.sql", e.Name())
		}
		sql, err := fs.ReadFile(supabase.Backend, "migrations/"+e.Name())
		if err != nil {
			return nil, err
		}
		out = append(out, Migration{Version: m[1], Name: m[2], SQL: string(sql)})
	}
	slices.SortFunc(out, func(a, b Migration) int { return strings.Compare(a.Version, b.Version) })
	return out, nil
}

func functionFiles(slug string) ([]supabaseapi.File, error) {
	var out []supabaseapi.File
	add := func(name string) error {
		data, err := fs.ReadFile(supabase.Backend, name)
		if err != nil {
			return err
		}
		out = append(out, supabaseapi.File{Path: "supabase/" + name, Data: data})
		return nil
	}
	entry := path.Join("functions", slug, "index.ts")
	if err := add(entry); err != nil {
		return nil, err
	}
	own, err := fs.Glob(supabase.Backend, path.Join("functions", slug, "*.ts"))
	if err != nil {
		return nil, err
	}
	shared, err := fs.Glob(supabase.Backend, "functions/_shared/*.ts")
	if err != nil {
		return nil, err
	}
	for _, name := range append(own, shared...) {
		if name == entry || strings.HasSuffix(name, "_test.ts") {
			continue
		}
		if err := add(name); err != nil {
			return nil, err
		}
	}
	for _, name := range []string{"functions/deno.json", "functions/deno.lock"} {
		if err := add(name); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func FunctionsHash() (string, error) {
	h := sha256.New()
	for _, slug := range Functions {
		files, err := functionFiles(slug)
		if err != nil {
			return "", err
		}
		for _, f := range files {
			_, _ = fmt.Fprintf(h, "%s\x00%d\x00", f.Path, len(f.Data))
			_, _ = h.Write(f.Data)
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

var Signature = sync.OnceValues(func() (string, error) {
	all, err := Migrations()
	if err != nil {
		return "", err
	}
	hash, err := FunctionsHash()
	if err != nil {
		return "", err
	}
	h := sha256.New()
	for _, m := range all {
		_, _ = fmt.Fprintf(h, "%s\x00", m.Version)
	}
	_, _ = fmt.Fprintf(h, "%d\x00%s", FunctionsVersion, hash)
	return hex.EncodeToString(h.Sum(nil)), nil
})

func IsLeaflet(applied []supabaseapi.Migration) bool {
	return slices.ContainsFunc(applied, func(m supabaseapi.Migration) bool { return m.Version == FirstMigration })
}

type Found struct {
	Projects   []supabaseapi.Project
	Unfinished []supabaseapi.Project
	Orgs       []supabaseapi.Organization
}

func IsLeafletName(name string) bool {
	rest, ok := strings.CutPrefix(name, ProjectName)
	if !ok {
		return false
	}
	if rest == "" {
		return true
	}
	n, err := strconv.Atoi(strings.TrimPrefix(rest, " "))
	return strings.HasPrefix(rest, " ") && err == nil && n >= 2
}

func Find(ctx context.Context, api *supabaseapi.Client) (Found, error) {
	var f Found
	var err error
	if f.Orgs, err = api.Organizations(ctx); err != nil {
		return f, err
	}
	projects, err := api.Projects(ctx)
	if err != nil {
		return f, err
	}
	projects = slices.DeleteFunc(projects, func(p supabaseapi.Project) bool {
		switch p.Status {
		case "REMOVED", "GOING_DOWN", "INIT_FAILED", "RESTORE_FAILED":
			return true
		}
		return false
	})
	applied := make([][]supabaseapi.Migration, len(projects))
	failed := make([]error, len(projects))
	var wg sync.WaitGroup
	for i, p := range projects {
		if !p.Healthy() {
			continue
		}
		wg.Go(func() {
			defer guard.RecoverAs(&failed[i])
			applied[i], failed[i] = api.Migrations(ctx, p.Ref)
		})
	}
	wg.Wait()
	for i, p := range projects {
		switch {
		case failed[i] != nil && IsLeafletName(p.Name) && ownName(p.Name):
			return f, failed[i]
		case failed[i] != nil:
		case !p.Healthy():
			if IsLeafletName(p.Name) {
				f.Unfinished = append(f.Unfinished, p)
			}
		case IsLeaflet(applied[i]) && ownName(p.Name):
			f.Projects = append(f.Projects, p)
		case len(applied[i]) == 0 && IsLeafletName(p.Name):
			f.Unfinished = append(f.Unfinished, p)
		}
	}
	byAge := func(a, b supabaseapi.Project) int { return strings.Compare(a.CreatedAt, b.CreatedAt) }
	slices.SortFunc(f.Projects, byAge)
	slices.SortFunc(f.Unfinished, byAge)
	return f, nil
}

func RegionGroup(now time.Time) string {
	_, offset := now.Zone()
	switch h := offset / 3600; {
	case h <= -2:
		return "americas"
	case h <= 4:
		return "emea"
	default:
		return "apac"
	}
}

var pollEvery = 5 * time.Second

func Create(ctx context.Context, api *supabaseapi.Client, org string) (supabaseapi.Project, error) {
	projects, err := api.Projects(ctx)
	if err != nil {
		return supabaseapi.Project{}, err
	}
	taken := map[string]bool{}
	for _, p := range projects {
		if p.OrganizationSlug == org {
			taken[p.Name] = true
		}
	}
	name := ProjectName
	for n := 2; taken[name]; n++ {
		name = fmt.Sprintf("%s %d", ProjectName, n)
	}
	p, err := api.CreateProject(ctx, name, org, RegionGroup(time.Now()))
	if err != nil {
		return p, err
	}
	return Ready(ctx, api, p)
}

// readyWithin is how long Ready waits for a project to come up: a restore
// takes minutes, and a project that takes much longer is stuck.
var readyWithin = 15 * time.Minute

// pollTries is how many times in a row a call Ready makes may fail in a way
// that passes, as the network's or a gateway's failures, before the wait
// ends with it. Each try waits twice as long as the one before.
const pollTries = 5

// failedStatuses are those of a project that will not come up on its own:
// it failed to start, to pause or to restore, or it is deleted or being
// deleted.
var failedStatuses = []string{"INIT_FAILED", "PAUSE_FAILED", "RESTORE_FAILED", "GOING_DOWN", "REMOVED"}

// tries counts the failures in a row of one of Ready's calls.
type tries int

// again counts a call's failure with err, and reports whether the call is
// to be made again: err may pass, and the call has not failed pollTries
// times in a row.
func (t *tries) again(err error) bool {
	*t++
	return *t < pollTries && passing(err)
}

func Ready(ctx context.Context, api *supabaseapi.Client, p supabaseapi.Project) (supabaseapi.Project, error) {
	ctx, cancel := context.WithTimeoutCause(ctx, readyWithin, errors.New(locales.ProvisionProjectSlow()))
	defer cancel()
	restored := false
	var polls, restores tries
	for !p.Healthy() {
		if slices.Contains(failedStatuses, p.Status) {
			return p, errors.New(locales.ProvisionProjectFailed())
		}
		if p.Status == "INACTIVE" && !restored {
			// A restore that failed for a moment is asked again only if the
			// project is still paused when next polled: one Supabase took,
			// though its answer was lost, has it restoring.
			switch err := api.Restore(ctx, p.Ref); {
			case err == nil:
				restored, restores = true, 0
			case ctx.Err() != nil:
				return p, context.Cause(ctx)
			case !restores.again(err):
				return p, err
			}
		}
		select {
		case <-ctx.Done():
			return p, context.Cause(ctx)
		case <-time.After(pollEvery << max(polls, restores)):
		}
		switch next, err := api.Project(ctx, p.Ref); {
		case err == nil:
			p, polls = next, 0
		case ctx.Err() != nil:
			return p, context.Cause(ctx)
		case !polls.again(err):
			return p, err
		}
	}
	return p, nil
}

// passing reports whether err may pass on its own: the network failed, or
// the API was down or too busy for the moment.
func passing(err error) bool {
	if e, ok := errors.AsType[*supabaseapi.Error](err); ok {
		return e.Status >= 500 || e.Status == http.StatusTooManyRequests || e.Status == http.StatusRequestTimeout
	}
	// A url.Error is a net.Error whatever went wrong, as a redirect refused:
	// what it wraps tells whether the network failed.
	if e, ok := errors.AsType[*url.Error](err); ok {
		err = e.Err
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	_, ok := errors.AsType[net.Error](err)
	return ok
}

func Setup(ctx context.Context, api *supabaseapi.Client, ref string, progress func(done, total int)) error {
	all, err := Migrations()
	if err != nil {
		return err
	}
	applied, err := api.Migrations(ctx, ref)
	if err != nil {
		return err
	}
	var missing []Migration
	for _, m := range all {
		if !slices.ContainsFunc(applied, func(a supabaseapi.Migration) bool { return a.Version == m.Version }) {
			missing = append(missing, m)
		}
	}
	hash, err := FunctionsHash()
	if err != nil {
		return err
	}
	secrets, err := api.Secrets(ctx, ref)
	if err != nil {
		return err
	}
	name := hashName(FunctionsVersion, hash)
	deploy := needsDeploy(secrets, name)
	total, done := len(missing), 0
	if deploy {
		total += len(Functions)
	}
	step := func() {
		done++
		if progress != nil {
			progress(done, total)
		}
	}
	for _, m := range missing {
		if err := api.Query(ctx, ref, migrationSQL(m)); err != nil && !appliedMeanwhile(err) {
			return supabaseapi.Failed(locales.ProvisionMigrationFailed(m.Name, err.Error()), err)
		}
		step()
	}
	open := errors.Join(closeSignUps(ctx, api, ref), hearSaves(ctx, api, ref), raiseUploadLimit(ctx, api, ref))
	if !deploy {
		return open
	}
	// Another device may have set the project up since the secrets were
	// read, with a build as new as this one or newer: deploying over its
	// functions would leave its marker on older ones, and that build would
	// never deploy again. So they are read again just before the deploy,
	// and the markers it replaces are those found then.
	if secrets, err = api.Secrets(ctx, ref); err != nil {
		return err
	}
	if !needsDeploy(secrets, name) {
		// The other device deployed the functions: their steps are done.
		if progress != nil {
			progress(total, total)
		}
		return open
	}
	for _, slug := range Functions {
		files, err := functionFiles(slug)
		if err != nil {
			return err
		}
		if err := api.DeployFunction(ctx, ref, slug, "supabase/functions/"+slug+"/index.ts", true, files); err != nil {
			return supabaseapi.Failed(locales.ProvisionDeployFailed(slug, err.Error()), err)
		}
		step()
	}
	for _, slug := range Retired {
		if err := api.DeleteFunction(ctx, ref, slug); err != nil && !notFound(err) {
			return err
		}
	}
	var old []string
	for _, s := range secrets {
		if strings.HasPrefix(s.Name, hashSecret) && s.Name != name {
			old = append(old, s.Name)
		}
	}
	if err := api.SetSecrets(ctx, ref, []supabaseapi.Secret{{Name: name, Value: hash}}); err != nil {
		return err
	}
	if len(old) > 0 {
		_ = api.DeleteSecrets(ctx, ref, old)
	}
	return open
}

var ErrSignUpsOpen = errors.New("provision: the project's sign-ups could not be closed yet")

func closeSignUps(ctx context.Context, api *supabaseapi.Client, ref string) error {
	closed := supabaseapi.SignUps{Disabled: true}
	s, err := api.SignUps(ctx, ref)
	if err == nil && s != closed {
		err = api.SetSignUps(ctx, ref, closed)
	}
	if err == nil || refusedForGood(err) {
		return nil
	}
	return fmt.Errorf("%w: %w", ErrSignUpsOpen, err)
}

var ErrUploadLimitLow = errors.New("provision: the project's upload limit could not be raised yet")

// raiseUploadLimit has the project's Storage take files of up to
// uploadLimit, as the recordings bucket does: the project's limit caps every
// bucket's, and starts at 50 MB. One an owner set higher stays. A plan that
// keeps it lower refuses for good, and files past it are refused as they go
// up.
func raiseUploadLimit(ctx context.Context, api *supabaseapi.Client, ref string) error {
	limit, err := api.UploadLimit(ctx, ref)
	if err == nil && limit < uploadLimit {
		err = api.SetUploadLimit(ctx, ref, uploadLimit)
	}
	if err == nil || refusedForGood(err) {
		return nil
	}
	return fmt.Errorf("%w: %w", ErrUploadLimitLow, err)
}

var ErrRealtimeWaits = errors.New("provision: Realtime has not made its messages yet")

const realtimeMark = "leaflet_realtime_waits"

const ensureSavesHeard = "do $leaflet$ begin if not public.ensure_page_saves_heard() then raise exception '" + realtimeMark + "'; end if; end $leaflet$;"

func hearSaves(ctx context.Context, api *supabaseapi.Client, ref string) error {
	err := api.Query(ctx, ref, ensureSavesHeard)
	if e, ok := errors.AsType[*supabaseapi.Error](err); ok && strings.Contains(e.Message, realtimeMark) {
		return ErrRealtimeWaits
	}
	if err != nil {
		return fmt.Errorf("%w: %w", ErrRealtimeWaits, err)
	}
	return nil
}

func notFound(err error) bool {
	e, ok := errors.AsType[*supabaseapi.Error](err)
	return ok && e.Status == http.StatusNotFound
}

func refusedForGood(err error) bool {
	e, ok := errors.AsType[*supabaseapi.Error](err)
	return ok && e.Status >= 400 && e.Status < 500 && e.Status != http.StatusRequestTimeout && e.Status != http.StatusTooManyRequests
}

const appliedMark = "leaflet_migration_applied"

func migrationSQL(m Migration) string {
	return "select pg_advisory_xact_lock(hashtext('supabase_migrations'));\n" +
		"create schema if not exists supabase_migrations;\n" +
		"create table if not exists supabase_migrations.schema_migrations (version text not null primary key, statements text[], name text);\n" +
		fmt.Sprintf("do $leaflet$ begin if exists (select 1 from supabase_migrations.schema_migrations where version = '%s') then raise exception '%s'; end if; end $leaflet$;\n", m.Version, appliedMark) +
		m.SQL + "\n;\n" +
		fmt.Sprintf("insert into supabase_migrations.schema_migrations (version, name) values ('%s', '%s');\n", m.Version, m.Name)
}

func appliedMeanwhile(err error) bool {
	e, ok := errors.AsType[*supabaseapi.Error](err)
	return ok && strings.Contains(e.Message, appliedMark)
}

func Owner(ctx context.Context, api *supabaseapi.Client, org string) (email, name string, err error) {
	members, err := api.Members(ctx, org)
	if err != nil {
		return "", "", err
	}
	members = slices.DeleteFunc(members, func(m supabaseapi.Member) bool { return m.Email == "" })
	if len(members) != 1 {
		return "", "", errors.New(locales.ProvisionWhichMember())
	}
	return members[0].Email, members[0].Name, nil
}

func Keys(ctx context.Context, api *supabaseapi.Client, ref string) (publishable, secret string, err error) {
	keys, err := api.APIKeys(ctx, ref)
	if err != nil {
		return "", "", err
	}
	var anon, service string
	for _, k := range keys {
		switch {
		case k.Type == "publishable" && publishable == "":
			publishable = k.APIKey
		case k.Type == "secret" && secret == "":
			secret = k.APIKey
		case k.Name == "anon":
			anon = k.APIKey
		case k.Name == "service_role":
			service = k.APIKey
		}
	}
	if publishable == "" || secret == "" {
		publishable, secret = anon, service
	}
	if publishable == "" || secret == "" {
		return "", "", errors.New(locales.ProvisionNoKeys())
	}
	return publishable, secret, nil
}
