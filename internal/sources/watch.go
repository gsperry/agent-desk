package sources

import (
	"context"
	"os"
	"strconv"
	"sync"
	"time"
)

// Controller loads sources.json, applies it, and applies it again when the
// file changes. A file that fails to load keeps the last good config and
// reports the error.
type Controller struct {
	Path string
	// Expand rewrites a loaded config before it is checked, as fixture
	// mode does for ${FIXTURES}. Nil leaves it as written.
	Expand func(Config) Config
	Apply  func(Config)

	mu    sync.Mutex
	cfg   Config
	err   error
	stamp string
}

// Info is the loaded config and the last load's error, for Settings.
type Info struct {
	Path   string `json:"path"`
	Config Config `json:"config"`
	Error  string `json:"error,omitempty"`
}

// Load reads the file now and applies it when it loads.
func (c *Controller) Load() {
	c.mu.Lock()
	c.stamp = stampOf(c.Path)
	c.mu.Unlock()
	cfg, err := read(c.Path)
	if err == nil && c.Expand != nil {
		cfg = c.Expand(cfg)
	}
	if err == nil {
		err = cfg.Validate()
	}
	c.mu.Lock()
	c.err = err
	if err == nil {
		c.cfg = cfg
	}
	applied := c.cfg
	c.mu.Unlock()
	if err == nil && c.Apply != nil {
		c.Apply(applied)
	}
}

// Run checks the file every two seconds and reloads it when its size,
// time or mode changes.
func (c *Controller) Run(ctx context.Context) {
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			c.mu.Lock()
			changed := stampOf(c.Path) != c.stamp
			c.mu.Unlock()
			if changed {
				c.Load()
			}
		}
	}
}

func (c *Controller) Info() Info {
	c.mu.Lock()
	defer c.mu.Unlock()
	i := Info{Path: c.Path, Config: c.cfg}
	if i.Config.Sources == nil {
		i.Config.Sources = []Source{}
	}
	if c.err != nil {
		i.Error = c.err.Error()
	}
	return i
}

func stampOf(path string) string {
	info, err := os.Stat(path)
	if err != nil {
		return "missing"
	}
	return info.ModTime().String() + "/" + info.Mode().String() + "/" + strconv.FormatInt(info.Size(), 10)
}
