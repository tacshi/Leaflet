package app

import (
	"bytes"
	"crypto/rand"
	"errors"
	"image"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/netimage"

	"leaflet/internal/doc"
	"leaflet/internal/export"
	"leaflet/internal/web"
)

// Pictures show through MyGo's netimage, which downloads what is on screen
// first, keeps bitmaps no larger than they show, and keeps web pictures on
// disk as long as their servers' caching headers say, so a page shows them
// at once after a restart or offline. imageCache adds what Leaflet needs on
// top: pictures come only from the library's own files and public addresses,
// one too large to decode is refused, and an animated GIF plays.
type imageCache struct {
	root    string
	mu      sync.Mutex
	gifs    map[string]*gifData
	players map[string]*gifPlayer
	making  map[string]bool
	failed  map[string]time.Time
	// cleared counts clears: a player made across one is closed.
	cleared int

	failCtx  *ui.Context
	failSig  *ui.Signal[uint64]
	failPost func(func())
}

type gifData struct {
	data []byte
	used time.Time
}

type gifPlayer struct {
	p       *ui.VideoPlayer
	dec     ui.VideoDecoder
	link    string
	shown   time.Time
	mounted int
}

const (
	playerIdle = 30 * time.Second
	// gifIdle is how long an animated GIF's bytes stay once it's not shown.
	gifIdle      = 2 * time.Minute
	imageRetryIn = 10 * time.Second
	// maxPictureBytes bounds a picture from the web, as web.Fetch does.
	maxPictureBytes = 20 << 20
	maxPixels       = doc.MaxPixels
	maxGIFPixels    = 200_000_000
	// cardSide bounds a link card's 150×96 picture, at 3 pixels a DIP.
	// factSide bounds a fact card's picture, up to 190×237.5 DIP: cut to
	// fill it, a 16:9 photo's longest side shows up to 422 DIP, about 1270
	// pixels at 3 a DIP. previewSide bounds a file's preview, which fills
	// the window.
	cardSide    = 450
	factSide    = 1280
	previewSide = 4096
)

var (
	errTooLarge   = errors.New("picture too large")
	errNotOwnFile = export.ErrNotOwnFile
	errNotPicture = errors.New("not a picture's link")
)

var (
	imageClientOnce  sync.Once
	activeImageCache atomic.Pointer[imageCache]
)

// newImageCache makes the cache netimage downloads through: netimage's client
// is installed once and delegates through activeImageCache so concurrent
// callers never race on netimage's global HTTP client.
func newImageCache(root string) *imageCache {
	ic := &imageCache{
		root:    root,
		gifs:    map[string]*gifData{},
		players: map[string]*gifPlayer{},
		making:  map[string]bool{},
		failed:  map[string]time.Time{},
	}
	activeImageCache.Store(ic)
	imageClientOnce.Do(func() {
		netimage.SetClient(&http.Client{Transport: pictureTransport{web: web.Transport()}})
	})
	return ic
}

// get returns the picture at link, nil while it comes; failed says the last
// try failed, which netimage tries again a while later as views ask. Call get
// inside a reactive scope (a DynamicOn compute, Show condition, Memo or
// binding) while a window's context is current. side bounds the bitmap's
// longest side, 0 for netimage's default.
func (ic *imageCache) get(link string, side int) (pic ui.ImageSource, failed bool) {
	if link == "" || ic == nil {
		return nil, false
	}
	key, ok := pictureKey(link)
	if !ok {
		return nil, true
	}
	src := netimage.Load(key, netimage.Options{MaxSide: side}).Get()
	if src != nil {
		return src, false
	}
	return nil, ic.isFailed(key)
}

// pictureView shows the picture at link, sharing the bitmap get returns for
// the same link and side.
func pictureView(link string, o netimage.Options) ui.Element {
	key, _ := pictureKey(link)
	return netimage.Image(key, o)
}

func (ic *imageCache) isFailed(key string) bool {
	c := ui.Current()
	ic.mu.Lock()
	if ic.failCtx != c || ic.failSig == nil {
		ic.failCtx = c
		ic.failSig = ui.NewSignal(uint64(0))
		ic.failPost = c.Post
	}
	sig := ic.failSig
	ic.mu.Unlock()
	sig.Get()

	ic.mu.Lock()
	at, ok := ic.failed[key]
	ic.mu.Unlock()
	return ok && time.Since(at) < imageRetryIn
}

func (ic *imageCache) recordOutcome(key string, ok bool) {
	if ic == nil || key == "" {
		return
	}
	ic.mu.Lock()
	changed := false
	if ok {
		if _, had := ic.failed[key]; had {
			delete(ic.failed, key)
			changed = true
		}
	} else {
		ic.failed[key] = time.Now()
		changed = true
	}
	sig, post := ic.failSig, ic.failPost
	ic.mu.Unlock()
	if changed && sig != nil && post != nil {
		post(func() { sig.Set(sig.Peek() + 1) })
	}
}

// fileURL is the link a picture of the library's is read by.
func fileURL(path string) string {
	p := filepath.ToSlash(path)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p // C:/… on Windows
	}
	return (&url.URL{Scheme: "file", Path: p}).String()
}

func filePath(u *url.URL) string {
	p := u.Path
	if runtime.GOOS == "windows" {
		p = strings.TrimPrefix(p, "/")
	}
	return filepath.FromSlash(p)
}

// libraryHost stands for this computer in the links netimage reads the
// library's files by, as it takes only http and https ones. It is another
// each run, so that no page, picture or redirect can name it.
var libraryHost = strings.ToLower(rand.Text()) + ".invalid"

// pictureKey is the link netimage and imageCache know the picture at link by,
// the same however link is spelled; ok is false for a link that can't be a
// picture's.
func pictureKey(link string) (key string, ok bool) {
	u, err := url.Parse(link)
	if err != nil {
		return "", false
	}
	switch u.Scheme {
	case "http", "https":
	case "file":
		u.Scheme, u.Host = "http", libraryHost
	default:
		return "", false
	}
	if u.Host == "" || u.Opaque != "" {
		return "", false
	}
	return u.String(), true
}

func (ic *imageCache) keepGIF(key string, data []byte) {
	ic.mu.Lock()
	defer ic.mu.Unlock()
	ic.gifs[key] = &gifData{data: data, used: time.Now()}
}

// player returns a player of the animated GIF at link for the block, nil
// while it's made, or for a picture that doesn't move. done is called once
// it's made.
func (ic *imageCache) player(link, block string, done func()) *ui.VideoPlayer {
	gif, _ := pictureKey(link)
	key := gif + "#" + block
	ic.mu.Lock()
	defer ic.mu.Unlock()
	g, ok := ic.gifs[gif]
	if !ok || ic.making[key] {
		return nil
	}
	g.used = time.Now()
	if gp, ok := ic.players[key]; ok {
		gp.shown = time.Now()
		if gp.p == nil && gp.dec != nil {
			p, err := ui.NewVideoPlayer(gp.dec)
			gp.dec = nil
			if err != nil {
				log.Printf("gif %s: %v", link, err)
				delete(ic.players, key)
				return nil
			}
			p.SetLoop(true)
			gp.p = p
		}
		return gp.p
	}
	ic.making[key] = true
	data, cleared := g.data, ic.cleared
	go func() {
		d, err := ui.NewGIFDecoder(data)
		if err != nil {
			log.Printf("gif %s: %v", link, err)
		}
		ic.mu.Lock()
		delete(ic.making, key)
		if d != nil {
			if ic.cleared != cleared {
				if c, ok := d.(io.Closer); ok {
					_ = c.Close()
				}
			} else {
				ic.players[key] = &gifPlayer{dec: d, link: gif, shown: time.Now()}
			}
		}
		ic.mu.Unlock()
		if done != nil {
			done()
		}
	}()
	return nil
}

// holdPlayer marks an animated GIF player as mounted by block.
func (ic *imageCache) holdPlayer(block string, p *ui.VideoPlayer) {
	if ic == nil || block == "" || p == nil {
		return
	}
	suffix := "#" + block
	now := time.Now()
	ic.mu.Lock()
	for key, gp := range ic.players {
		if gp.p == p && strings.HasSuffix(key, suffix) {
			gp.mounted++
			gp.shown = now
			if g, ok := ic.gifs[gp.link]; ok {
				g.used = now
			}
			break
		}
	}
	ic.mu.Unlock()
}

// releasePlayer decrements a mounted GIF player's count and closes it when unmounted.
func (ic *imageCache) releasePlayer(block string, p *ui.VideoPlayer) {
	if ic == nil || block == "" || p == nil {
		return
	}
	suffix := "#" + block
	now := time.Now()
	ic.mu.Lock()
	for key, gp := range ic.players {
		if gp.p == p && strings.HasSuffix(key, suffix) {
			gp.mounted--
			if g, ok := ic.gifs[gp.link]; ok {
				g.used = now
			}
			if gp.mounted <= 0 {
				gp.p.Close()
				delete(ic.players, key)
			}
			break
		}
	}
	ic.mu.Unlock()
}

// release closes the players of blocks no longer shown, and lets go of the
// GIFs not shown for a while. netimage lets go of its bitmap of such a GIF
// too, so that showing it again reads it again, and it plays.
func (ic *imageCache) release(now time.Time) {
	if ic == nil {
		return
	}
	var gone []string
	ic.mu.Lock()
	for key, gp := range ic.players {
		if gp.mounted > 0 {
			gp.shown = now
			if g, ok := ic.gifs[gp.link]; ok {
				g.used = now
			}
			continue
		}
		if now.Sub(gp.shown) < playerIdle {
			continue
		}
		if gp.p != nil {
			gp.p.Close()
		}
		if c, ok := gp.dec.(io.Closer); ok {
			_ = c.Close()
		}
		delete(ic.players, key)
	}
	for key, g := range ic.gifs {
		if now.Sub(g.used) >= gifIdle {
			delete(ic.gifs, key)
			gone = append(gone, key)
		}
	}
	ic.mu.Unlock()
	for _, key := range gone {
		netimage.Forget(key)
	}
}

// clear closes the players and empties netimage's memory and disk, as
// Settings' Clear and leaving an account do. netimage is emptied before the
// app made its cache too.
func (ic *imageCache) clear() {
	if ic != nil {
		ic.mu.Lock()
		for key, gp := range ic.players {
			if gp.p != nil {
				gp.p.Close()
			}
			if c, ok := gp.dec.(io.Closer); ok {
				_ = c.Close()
			}
			delete(ic.players, key)
		}
		clear(ic.gifs)
		clear(ic.failed)
		ic.cleared++
		ic.mu.Unlock()
	}
	forgetAllPictures()
}

// forgetAllPictures empties netimage's memory and its folder on disk.
var forgetAllPictures = netimage.Clear

// pictureTransport is how netimage downloads: the library's own files from
// disk, the web only at public addresses. It refuses what is too large, and
// keeps an animated GIF's bytes for its player.
type pictureTransport struct {
	ic  *imageCache
	web http.RoundTripper
}

func (t pictureTransport) cache() *imageCache {
	if t.ic != nil {
		return t.ic
	}
	return activeImageCache.Load()
}

func (t pictureTransport) RoundTrip(r *http.Request) (res *http.Response, retErr error) {
	ic := t.cache()
	key := firstURL(r)
	defer func() {
		ic.recordOutcome(key, retErr == nil && res != nil && res.StatusCode == http.StatusOK)
	}()
	var data []byte
	switch {
	case r.URL.Host == libraryHost:
		// Only as asked for: a page on the web can't redirect to a file.
		if r.Response != nil || ic == nil {
			return nil, errNotOwnFile
		}
		path := filePath(r.URL)
		if !inFolder(ic.root, path) {
			return nil, errNotOwnFile
		}
		d, err := os.ReadFile(path) // #nosec G304 -- in the library's folder
		if err != nil {
			return nil, err
		}
		data = d
		// It's on disk already: netimage keeps no copy.
		res = &http.Response{Status: "200 OK", StatusCode: http.StatusOK, Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1,
			Header: http.Header{"Cache-Control": {"no-store"}}, Request: r}
	case r.URL.Scheme == "http", r.URL.Scheme == "https":
		got, err := t.web.RoundTrip(r)
		if err != nil || got.StatusCode != http.StatusOK {
			return got, err
		}
		d, err := io.ReadAll(io.LimitReader(got.Body, maxPictureBytes+1))
		_ = got.Body.Close()
		if err != nil {
			return nil, err
		}
		if len(d) > maxPictureBytes {
			return nil, errTooLarge
		}
		res, data = got, d
	default:
		return nil, errNotPicture
	}
	if err := checkPixels(data); err != nil {
		return nil, err
	}
	if animatedGIF(data) && ic != nil {
		ic.keepGIF(key, data)
		// Kept in memory only, as its player is, so it plays after a restart.
		res.Header.Set("Cache-Control", "no-store")
	}
	res.Body = io.NopCloser(bytes.NewReader(data))
	res.ContentLength = int64(len(data))
	res.Header.Del("Content-Encoding")
	return res, nil
}

// firstURL is the link asked for, before redirects: the picture's key.
func firstURL(r *http.Request) string {
	for r.Response != nil && r.Response.Request != nil {
		r = r.Response.Request
	}
	if r == nil || r.URL == nil {
		return ""
	}
	return r.URL.String()
}

// checkPixels refuses a picture too large to decode. One whose size can't
// be read isn't a bitmap the decoders read, so it can only be drawn as an
// SVG, whose paths take no pixels of its size.
func checkPixels(data []byte) error {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	// Divided rather than multiplied, so no claimed size overflows.
	if cfg.Width > 0 && cfg.Height > maxPixels/cfg.Width {
		return errTooLarge
	}
	if _, area := gifFrames(data); area > maxGIFPixels {
		return errTooLarge
	}
	return nil
}

func animatedGIF(data []byte) bool {
	n, _ := gifFrames(data)
	return n > 1
}

func gifFrames(data []byte) (frames, area int) {
	if !bytes.HasPrefix(data, []byte("GIF8")) || len(data) < 13 {
		return 0, 0
	}
	table := func(packed byte) int {
		if packed&0x80 == 0 {
			return 0
		}
		return 3 << (packed&7 + 1)
	}
	skip := func(i int) int {
		for i < len(data) && data[i] != 0 {
			i += 1 + int(data[i])
		}
		return i + 1
	}
	i := 13 + table(data[10])
	for i < len(data) {
		switch data[i] {
		case 0x21:
			i = skip(i + 2)
		case 0x2C:
			if i+10 > len(data) {
				return frames, area
			}
			w, h := int(data[i+5])|int(data[i+6])<<8, int(data[i+7])|int(data[i+8])<<8
			frames, area = frames+1, area+w*h
			i = skip(i + 10 + table(data[i+9]) + 1)
		default:
			return frames, area
		}
	}
	return frames, area
}
