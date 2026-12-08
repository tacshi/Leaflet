package mcp

import (
	"errors"
	"fmt"
	"log"
	"mime"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"leaflet/internal/agents"
	"leaflet/internal/doc"
	"leaflet/internal/store"
)

// MaxUploads is how many files one upload_files call adds at most.
const MaxUploads = 100

type upload struct {
	path, alt string
	position  any
	file      *os.File
}

func closeUploads(files []upload) {
	for _, u := range files {
		if u.file != nil {
			_ = u.file.Close()
		}
	}
}

// uploadFiles adds files on this computer to a page, as the app's Upload
// does, each as its block: a picture for an image, a file card otherwise. A
// file goes after the one before it in the call, or where its position says;
// the first without one at the end of the page. The files are copied once the
// page takes their positions, and taken off again when it does not keep them.
func (t *pageTools) uploadFiles(args map[string]any) (map[string]any, error) {
	st := t.s.st
	p, err := t.page(args, true)
	if err != nil {
		return nil, err
	}
	// An agent may be steered by what it reads, and a file of the user's put
	// in a page other people have, or anyone with its public link, would be
	// theirs to open. Another of the user's computers may serve the link,
	// which the app checks while it runs: without its check, no file goes in.
	if t.app {
		linked, known := st.PublicLink(p.ID)
		switch {
		case agents.OthersHave(st, p) || linked:
			return nil, toolErr("Other people may have this page, as those it is shared with or anyone with its public link: a file added to it would be theirs to open. The user can add it themselves, in the app.")
		case !known:
			return nil, toolErr("Leaflet cannot tell now whether another of the user's computers serves a public link of this page: the app checks while it runs, online. The user can open Leaflet on this computer and ask again, or add the file themselves, in the app.")
		}
	}
	files, err := t.uploads(args["files"])
	if err != nil {
		return nil, err
	}
	defer closeUploads(files)
	var added []store.File
	out, err := t.onPage("upload_files", args, func(x *agents.Executor) map[string]any {
		return agents.ToolAnswer(placeUploads(x, st, p.ID, files, &added))
	})
	if err != nil || out["error"] != nil {
		for _, f := range added {
			if err := st.DeleteFile(f); err != nil {
				log.Printf("mcp: file %s: %v", f.Name, err)
			}
		}
	}
	return out, err
}

// placeUploads puts files in the page x edits, copying them the first time
// it is called: a page that changed while it was saved has it called again,
// with the files copied already.
func placeUploads(x *agents.Executor, st *store.Store, pageID string, files []upload, added *[]store.File) (map[string]any, error) {
	at := make([]*doc.Position, len(files))
	for i, u := range files {
		if u.position == nil {
			continue
		}
		pos, err := x.Position(u.position)
		if te := (*doc.ToolError)(nil); errors.As(err, &te) {
			return nil, toolErr(fmt.Sprintf("files[%d].position: %s", i, te.Message))
		} else if err != nil {
			return nil, err
		}
		at[i] = &pos
	}
	for _, u := range files[len(*added):] {
		var f store.File
		var err error
		if u.file != nil {
			f, err = st.AddFileFrom(filepath.Base(u.path), u.file, "", pageID, mime.TypeByExtension(strings.ToLower(filepath.Ext(u.path))))
		} else {
			f, err = st.AddFile(u.path, "", pageID, mime.TypeByExtension(strings.ToLower(filepath.Ext(u.path))))
		}
		if err != nil {
			return nil, toolErr("Could not copy " + u.path + ": " + err.Error())
		}
		*added = append(*added, f)
	}
	ids := []string{}
	for i, f := range *added {
		n := store.FileBlock(f)
		if alt := strings.TrimSpace(files[i].alt); alt != "" && n.Type == "image" {
			n.Set("alt", alt)
		}
		pos := doc.Position{At: "end"}
		switch {
		case at[i] != nil:
			pos = *at[i]
		case i > 0:
			pos = doc.Position{After: ids[i-1]}
		}
		placed, err := x.Insert(pos, []*doc.Node{n})
		if err != nil {
			return nil, err
		}
		ids = append(ids, placed...)
	}
	return map[string]any{"inserted_ids": ids}, nil
}

// uploads is the files a call names, each a file on this computer. An agent
// outside the app adds pictures, audio, video and PDFs only: not the keys,
// settings and databases it could otherwise copy into a page that syncs.
func (t *pageTools) uploads(raw any) ([]upload, error) {
	list, ok := raw.([]any)
	if !ok || len(list) == 0 {
		return nil, toolErr("files must be a non-empty list of files, each with its path.")
	}
	if len(list) > MaxUploads {
		return nil, toolErr(fmt.Sprintf("At most %d files a call.", MaxUploads))
	}
	out := make([]upload, len(list))
	okAll := false
	defer func() {
		if !okAll {
			closeUploads(out)
		}
	}()
	for i, v := range list {
		var u upload
		switch v := v.(type) {
		case string:
			u.path = v
		case map[string]any:
			u.path, _ = v["path"].(string)
			u.alt, _ = v["alt"].(string)
			u.position = v["position"]
		default:
			return nil, toolErr(fmt.Sprintf("files[%d] must be an object with the file's path.", i))
		}
		path, real, f, err := openLocalFile(u.path)
		if err != nil {
			return nil, err
		}
		if t.app {
			if !mediaFile(path) || !mediaFile(real) {
				_ = f.Close()
				return nil, toolErr(filepath.Base(path) + " is not a picture, an audio or video file, or a PDF, the files an agent adds. The user can add it themselves, in the app.")
			}
		}
		u.path = path
		u.file = f
		out[i] = u
	}
	okAll = true
	return out, nil
}

// openLocalFile opens and validates the file at path, an absolute path, one
// starting with ~/, or a file:// URL: a regular file on this computer, not a folder.
func openLocalFile(path string) (string, string, *os.File, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", "", nil, toolErr("Each file needs its path.")
	}
	windows := runtime.GOOS == "windows"
	if strings.HasPrefix(strings.ToLower(path), "file://") {
		p, err := fileURLPath(path, windows)
		if err != nil {
			return "", "", nil, err
		}
		path = p
	}
	rest, home := cutHomePrefix(path, windows)
	if home {
		dir, err := os.UserHomeDir()
		if err != nil {
			return "", "", nil, err
		}
		path = filepath.Join(dir, rest)
	}
	if !filepath.IsAbs(path) {
		return "", "", nil, toolErr(path + " is not an absolute path: give the file's whole path.")
	}
	if !home && !onThisComputer(path, windows) {
		return "", "", nil, toolErr(path + " is not on this computer's own drives: Leaflet adds files from them only.")
	}
	path = filepath.Clean(path)
	linfo, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return "", "", nil, toolErr("No file at " + path + ".")
	} else if err != nil {
		return "", "", nil, toolErr("Could not open " + path + ": " + err.Error())
	}
	if windows && linfo.Mode()&os.ModeSymlink != 0 {
		if target, err := os.Readlink(path); err == nil && (strings.HasPrefix(target, `\\`) || strings.HasPrefix(target, `//`)) {
			return "", "", nil, toolErr(path + " is not on this computer's own drives: Leaflet adds files from them only.")
		}
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", "", nil, toolErr("No file at " + path + ".")
		}
		return "", "", nil, toolErr("Could not open " + path + ": " + err.Error())
	}
	if !onThisComputer(real, windows) {
		return "", "", nil, toolErr(path + " is not on this computer's own drives: Leaflet adds files from them only.")
	}
	f, err := os.Open(real) // #nosec G304
	if err != nil {
		if os.IsNotExist(err) {
			return "", "", nil, toolErr("No file at " + path + ".")
		}
		return "", "", nil, toolErr("Could not open " + path + ": " + err.Error())
	}
	info, err := f.Stat()
	switch {
	case err != nil:
		_ = f.Close()
		return "", "", nil, toolErr("Could not open " + path + ": " + err.Error())
	case info.IsDir():
		_ = f.Close()
		return "", "", nil, toolErr(path + " is a folder: give the files in it, each with its path.")
	case !info.Mode().IsRegular():
		_ = f.Close()
		return "", "", nil, toolErr(path + " is not a file.")
	}
	return path, real, f, nil
}

func fileURLPath(raw string, windows bool) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host != "" && !strings.EqualFold(u.Host, "localhost") {
		return "", toolErr(raw + " is not a file on this computer.")
	}
	p := u.Path
	if windows {
		if len(p) >= 3 && p[0] == '/' && isDriveLetter(p[1]) && p[2] == ':' {
			p = p[1:]
		}
		p = strings.ReplaceAll(p, "/", `\`)
	}
	return p, nil
}

// onThisComputer is whether path, an absolute path, as Windows takes it with
// windows, is on a drive of this computer, as C:\: Windows opens a share of
// another (\\host\share, //host/share, \\?\UNC\host\share) or a device path
// over the network, handing the host a path names the user's sign-in.
func onThisComputer(path string, windows bool) bool {
	if !windows {
		return true
	}
	return len(path) >= 3 && isDriveLetter(path[0]) && path[1] == ':' && (path[2] == '\\' || path[2] == '/')
}

func isDriveLetter(b byte) bool {
	return b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z'
}

func cutHomePrefix(path string, windows bool) (string, bool) {
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		return rest, true
	}
	if windows {
		return strings.CutPrefix(path, `~\`)
	}
	return "", false
}

func mediaFile(path string) bool {
	name := filepath.Base(path)
	return doc.ImageExts[strings.ToLower(filepath.Ext(name))] || doc.FileMediaType(name, "") != ""
}
