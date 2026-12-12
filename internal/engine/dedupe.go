package engine

import (
	"context"
	"crypto/sha256"
	enchex "encoding/hex"
	"image"
	"io"
	"math/bits"
	"os"
	"runtime"
	"sort"
	"sync"

	"github.com/disintegration/imaging"

	"github.com/lllll081926i/imageflow-go/internal/codec"
)

// DedupeItem describes one analyzed file participating in duplicate detection.
type DedupeItem struct {
	Path      string `json:"path"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
	FileSize  int64  `json:"file_size"`
	SHA256    string `json:"sha256"`
	DHash     uint64 `json:"dhash"`
	Exact     bool   `json:"exact"`
	Distance  int    `json:"distance"`
	Recommend bool   `json:"recommend"` // true for the best copy (highest pixels / size) to keep
}

// DedupeGroup is one cluster of exact or visually similar images.
type DedupeGroup struct {
	Exact bool         `json:"exact"`
	Items []DedupeItem `json:"items"`
}

// DedupeReport summarizes duplicate/similar image groups found across inputs.
type DedupeReport struct {
	TotalScanned int           `json:"total_scanned"`
	Groups       []DedupeGroup `json:"groups"`
	Duplicates   int           `json:"duplicates"`
	ReclaimBytes int64         `json:"reclaim_bytes"`
}

// FindDuplicates scans paths concurrently using exact SHA-256 and 64-bit perceptual dHash.
// maxHamming controls visual similarity tolerance (0 = exact perceptual match, 4-8 = similar).
func FindDuplicates(ctx context.Context, paths []string, maxHamming int) (DedupeReport, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	paths = cleanPaths(paths)
	rep := DedupeReport{TotalScanned: len(paths)}
	if len(paths) < 2 {
		return rep, nil
	}
	if maxHamming < 0 {
		maxHamming = 0
	}
	if maxHamming > 20 {
		maxHamming = 20
	}

	items := make([]DedupeItem, len(paths))
	valid := make([]bool, len(paths))
	workers := min(len(paths), min(6, max(1, runtime.GOMAXPROCS(0))))
	var (
		mu      sync.Mutex
		nextIdx int
		wg      sync.WaitGroup
	)
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			for {
				mu.Lock()
				if ctx.Err() != nil || nextIdx >= len(paths) {
					mu.Unlock()
					return
				}
				i := nextIdx
				nextIdx++
				mu.Unlock()
				if it, ok := fingerprintImage(paths[i]); ok {
					items[i] = it
					valid[i] = true
				}
			}
		}()
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return rep, err
	}

	active := make([]DedupeItem, 0, len(items))
	for i, ok := range valid {
		if ok {
			active = append(active, items[i])
		}
	}
	n := len(active)
	if n < 2 {
		return rep, nil
	}

	// Union-Find clustering on exact SHA-256 or dHash Hamming distance <= maxHamming.
	parent := make([]int, n)
	for i := range n {
		parent[i] = i
	}
	var find func(int) int
	find = func(x int) int {
		for parent[x] != x {
			parent[x] = parent[parent[x]]
			x = parent[x]
		}
		return x
	}
	union := func(a, b int) {
		ra, rb := find(a), find(b)
		if ra != rb {
			parent[rb] = ra
		}
	}

	for i := 0; i < n; i++ {
		for j := i + 1; j < n; j++ {
			if active[i].SHA256 == active[j].SHA256 || bits.OnesCount64(active[i].DHash^active[j].DHash) <= maxHamming {
				union(i, j)
			}
		}
	}

	clusters := map[int][]DedupeItem{}
	for i := range n {
		root := find(i)
		clusters[root] = append(clusters[root], active[i])
	}

	for _, members := range clusters {
		if len(members) < 2 {
			continue
		}
		// Sort best quality first: largest pixel count, then largest file size, then path.
		sort.SliceStable(members, func(i, j int) bool {
			pi := members[i].Width * members[i].Height
			pj := members[j].Width * members[j].Height
			if pi != pj {
				return pi > pj
			}
			if members[i].FileSize != members[j].FileSize {
				return members[i].FileSize > members[j].FileSize
			}
			return members[i].Path < members[j].Path
		})
		anchor := members[0]
		members[0].Recommend = true
		members[0].Exact = true
		allExact := true
		for k := 1; k < len(members); k++ {
			members[k].Exact = members[k].SHA256 == anchor.SHA256
			members[k].Distance = bits.OnesCount64(anchor.DHash ^ members[k].DHash)
			if !members[k].Exact {
				allExact = false
			}
			rep.Duplicates++
			rep.ReclaimBytes += members[k].FileSize
		}
		rep.Groups = append(rep.Groups, DedupeGroup{Exact: allExact, Items: members})
	}
	sort.SliceStable(rep.Groups, func(i, j int) bool {
		if len(rep.Groups[i].Items) != len(rep.Groups[j].Items) {
			return len(rep.Groups[i].Items) > len(rep.Groups[j].Items)
		}
		return rep.Groups[i].Items[0].Path < rep.Groups[j].Items[0].Path
	})
	return rep, nil
}

func fingerprintImage(path string) (DedupeItem, bool) {
	stat, err := os.Stat(path)
	if err != nil || stat.IsDir() {
		return DedupeItem{}, false
	}
	f, err := os.Open(path)
	if err != nil {
		return DedupeItem{}, false
	}
	h := sha256.New()
	_, copyErr := io.Copy(h, f)
	f.Close()
	if copyErr != nil {
		return DedupeItem{}, false
	}
	opened, err := codec.OpenSRGB(path)
	if err != nil {
		return DedupeItem{}, false
	}
	return DedupeItem{
		Path:     path,
		Width:    opened.Width,
		Height:   opened.Height,
		FileSize: stat.Size(),
		SHA256:   enchex.EncodeToString(h.Sum(nil)),
		DHash:    computeDHash(opened.Image),
	}, true
}

// computeDHash computes a 64-bit horizontal gradient difference hash over a 9x8 white-flattened grayscale sample.
func computeDHash(src image.Image) uint64 {
	small := imaging.Resize(src, 9, 8, imaging.Linear)
	var lum [8][9]uint16
	for y := range 8 {
		row := small.Pix[y*small.Stride:]
		for x := range 9 {
			o := x * 4
			a := int(row[o+3])
			// Flatten alpha onto white so transparent black icons retain distinct silhouettes.
			r := (int(row[o+0])*a + 255*(255-a) + 127) / 255
			g := (int(row[o+1])*a + 255*(255-a) + 127) / 255
			b := (int(row[o+2])*a + 255*(255-a) + 127) / 255
			lum[y][x] = uint16(77*r + 150*g + 29*b)
		}
	}
	var hash uint64
	var bit uint
	for y := range 8 {
		for x := range 8 {
			if lum[y][x] > lum[y][x+1] {
				hash |= 1 << bit
			}
			bit++
		}
	}
	return hash
}
