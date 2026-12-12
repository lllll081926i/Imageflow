package thumbs

import (
	"bytes"
	"container/list"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"sync/atomic"

	"github.com/lllll081926i/imageflow-go/internal/codec"
)

const (
	MaxEdge       = 256
	MemoryEntries = 256
	MemoryBytes   = 32 << 20
	DiskFiles     = 800
	DiskBytes     = 128 << 20
)

type Info struct {
	Image    image.Image
	Data     []byte
	Width    int
	Height   int
	FromDisk bool
}

type memoryEntry struct {
	key  string
	info *Info
	size int
}

type inflightCall struct {
	done chan struct{}
	info *Info
	err  error
}

type Cache struct {
	mu       sync.Mutex
	lru      *list.List // front = newest, back = oldest
	entries  map[string]*list.Element
	inflight map[string]*inflightCall
	total    int
	dir      string
	writes   atomic.Uint64
}

func New() *Cache {
	c := &Cache{
		lru:      list.New(),
		entries:  map[string]*list.Element{},
		inflight: map[string]*inflightCall{},
	}
	base, err := os.UserCacheDir()
	if err == nil {
		dir := filepath.Join(base, "imageflow", "thumb_cache")
		if mkErr := os.MkdirAll(dir, 0o755); mkErr == nil {
			c.dir = dir
		}
	}
	return c
}

func keyFor(path string, modTimeNS, size int64) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%d|%d|%d|srgb-v1", path, modTimeNS, size, MaxEdge)))
	return hex.EncodeToString(sum[:])
}

func (c *Cache) Get(path string, modTimeNS, size int64) (*Info, error) {
	key := keyFor(path, modTimeNS, size)
	c.mu.Lock()
	if elem, ok := c.entries[key]; ok {
		c.lru.MoveToFront(elem)
		info := elem.Value.(*memoryEntry).info
		c.mu.Unlock()
		return info, nil
	}
	if call, ok := c.inflight[key]; ok {
		c.mu.Unlock()
		<-call.done
		return call.info, call.err
	}
	call := &inflightCall{done: make(chan struct{})}
	c.inflight[key] = call
	dir := c.dir
	c.mu.Unlock()

	var info *Info
	var err error
	if dir != "" {
		info, err = readDisk(dir, key)
	}
	if info == nil {
		info, err = render(path)
		if err == nil && dir != "" {
			c.writeDisk(dir, key, info.Data)
		}
	}
	if err == nil {
		c.remember(key, info)
	}

	c.mu.Lock()
	delete(c.inflight, key)
	call.info, call.err = info, err
	close(call.done)
	c.mu.Unlock()
	return info, err
}

func render(path string) (*Info, error) {
	thumb, err := codec.OpenThumbnail(path, MaxEdge)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := encoder.Encode(&buf, thumb); err != nil {
		return nil, err
	}
	b := thumb.Bounds()
	return &Info{Image: thumb, Data: buf.Bytes(), Width: b.Dx(), Height: b.Dy()}, nil
}

func readDisk(dir, key string) (*Info, error) {
	data, err := os.ReadFile(filepath.Join(dir, key+".png"))
	if err != nil {
		return nil, err
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	b := img.Bounds()
	if b.Dx() > MaxEdge || b.Dy() > MaxEdge {
		return nil, fmt.Errorf("缓存尺寸无效")
	}
	return &Info{Image: img, Data: data, Width: b.Dx(), Height: b.Dy(), FromDisk: true}, nil
}

func (c *Cache) writeDisk(dir, key string, data []byte) {
	target := filepath.Join(dir, key+".png")
	tmp, err := os.CreateTemp(dir, ".thumb-*")
	if err != nil {
		return
	}
	name := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(name)
		return
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return
	}
	if err := os.Rename(name, target); err != nil {
		os.Remove(name)
		return
	}
	if c.writes.Add(1)%32 == 0 {
		go pruneIfNeeded(dir)
	}
}

func pruneIfNeeded(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type fileEntry struct {
		name string
		size int64
		mod  int64
	}
	files := make([]fileEntry, 0, len(entries))
	var total int64
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		files = append(files, fileEntry{name: e.Name(), size: info.Size(), mod: info.ModTime().UnixNano()})
		total += info.Size()
	}
	if len(files) <= DiskFiles && total <= DiskBytes {
		return
	}
	sort.Slice(files, func(i, j int) bool { return files[i].mod < files[j].mod })
	remaining := len(files)
	for _, f := range files {
		if remaining <= DiskFiles && total <= DiskBytes {
			break
		}
		if err := os.Remove(filepath.Join(dir, f.name)); err == nil {
			remaining--
			total -= f.size
		}
	}
}

func infoMemBytes(info *Info) int {
	if info == nil {
		return 0
	}
	size := len(info.Data)
	if info.Image != nil {
		b := info.Image.Bounds()
		px := b.Dx() * b.Dy()
		switch info.Image.(type) {
		case *image.NRGBA64, *image.RGBA64:
			size += px * 8
		default:
			size += px * 4
		}
	}
	return size
}

func (c *Cache) remember(key string, info *Info) {
	size := infoMemBytes(info)
	if size <= 0 || size > 8<<20 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if elem, ok := c.entries[key]; ok {
		old := elem.Value.(*memoryEntry)
		c.total -= old.size
		old.info = info
		old.size = size
		c.total += size
		c.lru.MoveToFront(elem)
	} else {
		elem := c.lru.PushFront(&memoryEntry{key: key, info: info, size: size})
		c.entries[key] = elem
		c.total += size
	}
	for c.lru.Len() > MemoryEntries || c.total > MemoryBytes {
		back := c.lru.Back()
		if back == nil {
			break
		}
		entry := c.lru.Remove(back).(*memoryEntry)
		delete(c.entries, entry.key)
		c.total -= entry.size
	}
}

func (c *Cache) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.entries)
}

func (c *Cache) ClearMemory() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries = map[string]*list.Element{}
	c.lru.Init()
	c.total = 0
}

func (c *Cache) OrderLen() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.lru.Len()
}
