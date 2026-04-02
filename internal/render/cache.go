package render

import (
	"fmt"
	"strings"
	"sync"

	"golang.org/x/sync/singleflight"
	"gopkg.in/gographics/imagick.v3/imagick"
)

type renderCache struct {
	mu sync.RWMutex

	originals   map[string]*imagick.MagickWand
	panels      map[string]*imagick.MagickWand
	backgrounds map[string]*imagick.MagickWand
	gradients   map[string]*imagick.MagickWand
	vignettes   map[string]*imagick.MagickWand

	group singleflight.Group
}

func newRenderCache() *renderCache {
	return &renderCache{
		originals:   make(map[string]*imagick.MagickWand),
		panels:      make(map[string]*imagick.MagickWand),
		backgrounds: make(map[string]*imagick.MagickWand),
		gradients:   make(map[string]*imagick.MagickWand),
		vignettes:   make(map[string]*imagick.MagickWand),
	}
}

func (c *renderCache) CloneOriginal(path string) (*imagick.MagickWand, bool) {
	return c.cloneFrom(c.originals, path)
}

func (c *renderCache) ClonePanel(key string) (*imagick.MagickWand, bool) {
	return c.cloneFrom(c.panels, key)
}

func (c *renderCache) CloneBackground(key string) (*imagick.MagickWand, bool) {
	return c.cloneFrom(c.backgrounds, key)
}

func (c *renderCache) CloneGradient(key string) (*imagick.MagickWand, bool) {
	return c.cloneFrom(c.gradients, key)
}

func (c *renderCache) CloneVignette(key string) (*imagick.MagickWand, bool) {
	return c.cloneFrom(c.vignettes, key)
}

func (c *renderCache) StoreOriginal(path string, mw *imagick.MagickWand) {
	c.store(c.originals, path, mw)
}

func (c *renderCache) StorePanel(key string, mw *imagick.MagickWand) {
	c.store(c.panels, key, mw)
}

func (c *renderCache) StoreBackground(key string, mw *imagick.MagickWand) {
	c.store(c.backgrounds, key, mw)
}

func (c *renderCache) StoreGradient(key string, mw *imagick.MagickWand) {
	c.store(c.gradients, key, mw)
}

func (c *renderCache) StoreVignette(key string, mw *imagick.MagickWand) {
	c.store(c.vignettes, key, mw)
}

func (c *renderCache) Once(key string, build func() error) error {
	_, err, _ := c.group.Do(key, func() (any, error) {
		return nil, build()
	})
	return err
}

func (c *renderCache) Destroy() {
	c.mu.Lock()
	defer c.mu.Unlock()

	destroyMap(c.originals)
	destroyMap(c.panels)
	destroyMap(c.backgrounds)
	destroyMap(c.gradients)
	destroyMap(c.vignettes)
}

func destroyMap(items map[string]*imagick.MagickWand) {
	for key, mw := range items {
		mw.Destroy()
		delete(items, key)
	}
}

func (c *renderCache) cloneFrom(items map[string]*imagick.MagickWand, key string) (*imagick.MagickWand, bool) {
	c.mu.RLock()
	mw := items[key]
	c.mu.RUnlock()
	if mw == nil {
		return nil, false
	}
	return mw.Clone(), true
}

func (c *renderCache) store(items map[string]*imagick.MagickWand, key string, mw *imagick.MagickWand) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if existing := items[key]; existing != nil {
		return
	}
	items[key] = mw.Clone()
}

func imageKey(parts ...any) string {
	var b strings.Builder
	for i, part := range parts {
		if i > 0 {
			b.WriteByte('|')
		}
		b.WriteString(fmt.Sprint(part))
	}
	return b.String()
}

func loadSourceImage(cache *renderCache, path string) (*imagick.MagickWand, error) {
	if cache != nil {
		if mw, ok := cache.CloneOriginal(path); ok {
			return mw, nil
		}
		if err := cache.Once("original:"+path, func() error {
			if cached, ok := cache.CloneOriginal(path); ok {
				cached.Destroy()
				return nil
			}
			mw := imagick.NewMagickWand()
			if err := mw.ReadImage(path); err != nil {
				mw.Destroy()
				return fmt.Errorf("ReadImage %s: %w", path, err)
			}
			mw.SetFirstIterator()
			cache.StoreOriginal(path, mw)
			mw.Destroy()
			return nil
		}); err != nil {
			return nil, err
		}
		if mw, ok := cache.CloneOriginal(path); ok {
			return mw, nil
		}
		return nil, fmt.Errorf("source image missing from cache: %s", path)
	}

	mw := imagick.NewMagickWand()
	if err := mw.ReadImage(path); err != nil {
		mw.Destroy()
		return nil, fmt.Errorf("ReadImage %s: %w", path, err)
	}
	mw.SetFirstIterator()
	return mw, nil
}
