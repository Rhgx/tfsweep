// Package ui serves the local web interface: a page on 127.0.0.1 that edits the build options, says what
// a build would remove and runs builds. The page and its JSON API are guarded by a one-time token.
package ui

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"time"

	"tfsweep/internal/build"
	"tfsweep/internal/eras"
	"tfsweep/internal/preview"
)

// Backend is the part of *build.Game the UI uses.
type Backend interface {
	TFDir() string
	NamedUpdates() []eras.Update
	Items() []build.ItemInfo
	Effects() []build.EffectInfo
	PaintWeapons() []build.WeaponInfo
	SheenWeapons() []build.WeaponInfo
	Plan(opts build.Options) (*build.Plan, error)
	Build(opts build.Options) (*build.Result, error)
	Status(opts build.Options) (*build.Status, error)
	Clean(opts build.Options) error
	OtherMods(opts build.Options) ([]build.OtherMod, error)
	SetAside(opts build.Options, name string) (string, error)
	// Effect previews. They only read the game, with their own locking, so they are not serialized
	// with plans and builds.
	EffectBundle(id int) (*preview.EffectBundle, error)
	ParticleSprite(name string) ([]byte, error)
	Figure(class string) (*preview.Figure, error)
	Texture(path string, face int) ([]byte, error)
}

// Store holds the build package functions for saved options and defaults. Tests and the dev server
// replace them so they never touch the user's config file.
type Store struct {
	Load     func() (build.Options, error)
	Save     func(build.Options) error
	Defaults func() build.Options
}

// RunOptions configure Run.
type RunOptions struct {
	Addr string // listen address on the loopback interface; "" picks a free port on 127.0.0.1
	// Window shows the page in an app window (Windows and Linux); closing it ends Run. When the window
	// cannot be shown, OpenBrowser decides whether the browser opens instead.
	Window      bool
	OpenBrowser bool   // open the page in the default browser
	Store       *Store // nil uses the build package (config file in os.UserConfigDir)
	// Token replaces the random token. Only the dev server sets it, so the Vite proxy can send a known
	// cookie.
	Token string
}

// idleTimeout is how long the server waits for a heartbeat (sent every 4 seconds) before it assumes the
// page was closed.
const idleTimeout = 15 * time.Second

// startTimeout bounds the wait for the first heartbeat after opening the browser, so a page that never
// loads (as under Steam Deck Gaming Mode) does not leave the server running unseen.
const startTimeout = 3 * time.Minute

// The page is a Vite build of web/ in web/dist. Its tracked .gitkeep keeps the embed pattern valid on a
// checkout where the page was never built.
//
//go:generate pnpm --dir web install --frozen-lockfile
//go:generate pnpm --dir web build
//go:embed all:web/dist
var distFiles embed.FS

// Thumbnails of the named updates, "<date>.jpg", written by tools/genthumbs.
//
//go:embed updateart/*.jpg
var updateArt embed.FS

const notBuiltPage = `<!doctype html>
<meta charset="utf-8">
<title>TF Sweep</title>
<p>The interface is not built. Run <code>go generate ./internal/ui</code> and build TF Sweep again.</p>
`

// Run prints the page URL and serves the UI until the app window or the page is closed (no heartbeat for
// idleTimeout), or until startTimeout passes when the browser it opened never loads the page.
func Run(g Backend, opts RunOptions) error {
	store := buildStore()
	if opts.Store != nil {
		store = *opts.Store
	}
	addr := opts.Addr
	if addr == "" {
		addr = "127.0.0.1:0"
	}
	if err := checkLoopback(addr); err != nil {
		return err
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("ui: listen on %s: %w", addr, err)
	}

	s, err := newServer(g, store, ln.Addr().String())
	if err != nil {
		ln.Close()
		return err
	}
	if opts.Token != "" {
		s.token = opts.Token
	}
	defer s.close()

	url := "http://" + s.host + "/?token=" + s.token
	fmt.Println(url)

	srv := &http.Server{Handler: s, ReadHeaderTimeout: 10 * time.Second}
	stop := func() {
		shutdownCtx, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		srv.Shutdown(shutdownCtx)
	}
	served := make(chan error, 1)
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			served <- fmt.Errorf("ui: serve: %w", err)
			return
		}
		served <- nil
	}()

	// The app window exists only on Windows and Linux; elsewhere the browser opens without a message about it.
	if opts.Window && (runtime.GOOS == "windows" || runtime.GOOS == "linux") {
		err := showWindow(url)
		if err == nil {
			stop()
			return <-served
		}
		fmt.Printf("Could not open the app window (%v).\n", err)
		if opts.OpenBrowser {
			windowFailed(err)
		}
	}
	// Without a browser opened here, the user opens the printed address whenever they like.
	var firstBeat time.Duration
	if opts.OpenBrowser {
		if err := openBrowser(url); err != nil {
			fmt.Printf("Could not open the browser (%v). Open the address above.\n", err)
		} else {
			firstBeat = startTimeout
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go s.watchHeartbeat(ctx, idleTimeout, firstBeat, stop)
	return <-served
}

func checkLoopback(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("ui: invalid address %q: %w", addr, err)
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("ui: address %q is not a loopback IP address", addr)
	}
	return nil
}

// server is the HTTP handler. Calls into the backend are serialized: a build must not run while the
// same Game computes a plan.
type server struct {
	g      Backend
	store  Store
	host   string // "127.0.0.1:port", the only Host header accepted
	token  string
	cookie string
	mux    *http.ServeMux
	icons  *iconStore

	itemEntries   []entry
	effectEntries []entry
	paintEntries  []entry // weapons that take war paints
	sheenEntries  []entry // weapons that show a sheen
	spellEntries  []entry
	added         map[string]added // by named update date
	folders       []folder
	folderEntries map[string]*folderEntries // by folder date

	backend     sync.Mutex // guards calls into g and the plan below
	lastPlanKey string     // the options of lastPlan as JSON
	lastPlan    *build.Plan

	beatMu   sync.Mutex
	lastBeat time.Time // zero until the first heartbeat
}

func newServer(g Backend, store Store, host string) (*server, error) {
	tok := make([]byte, 32)
	if _, err := rand.Read(tok); err != nil {
		return nil, fmt.Errorf("ui: token: %w", err)
	}
	_, port, _ := net.SplitHostPort(host)
	s := &server{
		g:      g,
		store:  store,
		host:   host,
		token:  hex.EncodeToString(tok),
		cookie: "tfsweep_" + port, // cookies ignore the port; the name keeps instances apart
		icons:  newIconStore(g.TFDir()),
	}
	items, effects := g.Items(), g.Effects()
	s.added = addedByUpdate(g.NamedUpdates(), items, effects)
	for _, it := range items {
		s.itemEntries = append(s.itemEntries, entry{id: it.DefIndex, name: it.Name, lower: strings.ToLower(it.Name), released: it.Released, icon: it.Icon, slot: it.Slot})
	}
	for _, e := range effects {
		s.effectEntries = append(s.effectEntries, entry{id: e.ID, name: e.Name, lower: strings.ToLower(e.Name), released: e.Released, kind: effectTypes[e.Group]})
	}
	for _, w := range g.PaintWeapons() {
		s.paintEntries = append(s.paintEntries, weaponEntry(w))
	}
	for _, w := range g.SheenWeapons() {
		s.sheenEntries = append(s.sheenEntries, weaponEntry(w))
	}
	for _, sp := range build.Spells() {
		s.spellEntries = append(s.spellEntries, entry{id: sp.ID, name: sp.Name, lower: strings.ToLower(sp.Name)})
	}
	s.sortFolders(g.NamedUpdates())
	s.routes()
	return s, nil
}

func (s *server) close() error {
	return s.icons.close()
}

func (s *server) routes() {
	dist, err := fs.Sub(distFiles, "web/dist")
	if err != nil {
		panic(err) // the embedded directory is fixed at compile time
	}
	files := http.FileServerFS(dist)

	m := http.NewServeMux()
	if _, err := fs.Stat(dist, "index.html"); err == nil {
		m.Handle("GET /{$}", files)
		m.Handle("GET /favicon.svg", files)
		m.Handle("GET /assets/", files) // Vite's hashed scripts and styles
	} else {
		m.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write([]byte(notBuiltPage))
		})
	}
	m.HandleFunc("GET /api/state", s.handleState)
	m.HandleFunc("GET /api/icon", s.handleIcon)
	m.HandleFunc("GET /api/update-image", s.handleUpdateImage)
	m.HandleFunc("GET /api/effect", s.handleEffect)
	m.HandleFunc("GET /api/particle-sprite", s.handleParticleSprite)
	m.HandleFunc("GET /api/figure", s.handleFigure)
	m.HandleFunc("GET /api/texture", s.handleTexture)
	m.HandleFunc("POST /api/options", s.handleOptions)
	m.HandleFunc("POST /api/search", s.handleSearch)
	m.HandleFunc("POST /api/folder", s.handleFolder)
	m.HandleFunc("POST /api/build", s.handleBuild)
	m.HandleFunc("POST /api/uninstall", s.handleUninstall)
	m.HandleFunc("POST /api/set-aside", s.handleSetAside)
	m.HandleFunc("POST /api/heartbeat", s.handleHeartbeat)
	s.mux = m
}

// ServeHTTP checks the Host header and the token before routing. The first page load carries the
// token in the URL; it is moved into a cookie and the browser is redirected to the clean URL.
func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Host != s.host {
		http.Error(w, "wrong host", http.StatusForbidden)
		return
	}
	h := w.Header()
	// blob: images let the effect preview turn fetched sprites into textures through object URLs.
	h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: blob:; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")

	if q := r.URL.Query().Get("token"); q != "" {
		if !s.validToken(q) {
			http.Error(w, "invalid token", http.StatusForbidden)
			return
		}
		http.SetCookie(w, &http.Cookie{
			Name:     s.cookie,
			Value:    s.token,
			Path:     "/",
			HttpOnly: true,
			SameSite: http.SameSiteStrictMode,
		})
		if r.Method == http.MethodGet && r.URL.Path == "/" {
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
	} else if c, err := r.Cookie(s.cookie); err != nil || !s.validToken(c.Value) {
		http.Error(w, "missing or invalid token: open the address printed by TF Sweep", http.StatusForbidden)
		return
	}
	s.mux.ServeHTTP(w, r)
}

func (s *server) validToken(t string) bool {
	return subtle.ConstantTimeCompare([]byte(t), []byte(s.token)) == 1
}

func (s *server) handleHeartbeat(w http.ResponseWriter, r *http.Request) {
	s.beatMu.Lock()
	s.lastBeat = time.Now()
	s.beatMu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

// watchHeartbeat calls stop once a heartbeat has been seen and none arrived for timeout, or when no
// heartbeat at all arrived within firstBeat (0 waits for the first one indefinitely).
func (s *server) watchHeartbeat(ctx context.Context, timeout, firstBeat time.Duration, stop func()) {
	tick := time.NewTicker(min(timeout/4, time.Second))
	defer tick.Stop()
	started := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			s.beatMu.Lock()
			last := s.lastBeat
			s.beatMu.Unlock()
			if !last.IsZero() && time.Since(last) > timeout ||
				last.IsZero() && firstBeat > 0 && time.Since(started) > firstBeat {
				stop()
				return
			}
		}
	}
}
