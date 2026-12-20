package devmock

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"hash/crc32"
	"math"
	"strconv"
	"strings"
	"sync"
)

type rgb [3]float64

func hexColour(value string) rgb {
	value = strings.TrimLeft(value, "#")
	var out rgb
	for i := 0; i < 3; i++ {
		n, _ := strconv.ParseUint(value[i*2:i*2+2], 16, 8)
		out[i] = float64(n)
	}
	return out
}

func mix(a, b rgb, t float64) rgb {
	return rgb{a[0] + (b[0]-a[0])*t, a[1] + (b[1]-a[1])*t, a[2] + (b[2]-a[2])*t}
}

// shape is one soft-edged cover element: kind is circle (x, y, r), ring
// (x, y, r, width), band (y0, y1) or rect (x0, y0, x1, y1).
type shape struct {
	kind   string
	args   []float64
	colour string
}

type cover struct {
	top, bottom string
	shapes      []shape
}

// Covers are abstract on purpose: fixtures with distinct palettes, not fake
// real albums.
var covers = map[string]cover{
	"low-tide": {"#f39a4a", "#6e1a2a", []shape{
		{"circle", []float64{0.5, 0.40, 0.21}, "#ffd99a"}, {"band", []float64{0.70, 1.0}, "#47121f"}, {"band", []float64{0.64, 0.70}, "#b43f2c"}}},
	"blue-hour": {"#16234f", "#060914", []shape{
		{"ring", []float64{0.62, 0.38, 0.26, 0.012}, "#7fb6d6"}, {"circle", []float64{0.30, 0.70, 0.16}, "#28457c"},
		{"band", []float64{0.86, 0.875}, "#5fa3b8"}}},
	"white-rooms": {"#f6f4ee", "#e9e6dc", []shape{
		{"rect", []float64{0.12, 0.70, 0.22, 0.88}, "#1d1c1a"}, {"circle", []float64{0.66, 0.34, 0.15}, "#d9d4c6"}}},
	"monochrome": {"#8a8a88", "#2a2a29", []shape{
		{"rect", []float64{0.0, 0.18, 1.0, 0.26}, "#f0efeb"}, {"rect", []float64{0.0, 0.56, 1.0, 0.60}, "#121212"},
		{"circle", []float64{0.72, 0.78, 0.10}, "#d6d5d1"}}},
	"fern-static": {"#1e4d2b", "#0b1f12", []shape{
		{"circle", []float64{0.35, 0.35, 0.24}, "#9bc53d"}, {"circle", []float64{0.62, 0.62, 0.20}, "#2f7a43"}}},
	"velvet-signal": {"#7c1446", "#2a0418", []shape{
		{"ring", []float64{0.5, 0.5, 0.30, 0.03}, "#ff5d8f"}, {"circle", []float64{0.5, 0.5, 0.12}, "#ffc1d3"}}},
	"harbour-lights": {"#0f5d63", "#062a2e", []shape{
		{"circle", []float64{0.24, 0.30, 0.09}, "#f2c84b"}, {"circle", []float64{0.50, 0.30, 0.09}, "#f2c84b"},
		{"circle", []float64{0.76, 0.30, 0.09}, "#f2c84b"}, {"band", []float64{0.62, 1.0}, "#0a3d42"}}},
}

// HasCover reports whether key names a generated cover.
func HasCover(key string) bool {
	_, ok := covers[key]
	return ok
}

var (
	artMu    sync.Mutex
	artCache = map[string][]byte{}
)

func coverage(s shape, x, y, edge float64) float64 {
	a := s.args
	clamp := func(v float64) float64 { return math.Min(1, math.Max(0, v)) }
	switch s.kind {
	case "circle":
		return clamp(0.5 - (math.Hypot(x-a[0], y-a[1])-a[2])/edge)
	case "ring":
		return clamp(0.5 - (math.Abs(math.Hypot(x-a[0], y-a[1])-a[2])-a[3])/edge)
	case "band":
		if a[0] <= y && y < a[1] {
			return 1
		}
	case "rect":
		if a[0] <= x && x < a[2] && a[1] <= y && y < a[3] {
			return 1
		}
	}
	return 0
}

// Artwork returns PNG bytes for a cover key (generated once, then cached).
// It returns nil for an unknown key.
func Artwork(key string) []byte {
	const size = 360
	artMu.Lock()
	if png, ok := artCache[key]; ok {
		artMu.Unlock()
		return png
	}
	artMu.Unlock()
	spec, ok := covers[key]
	if !ok {
		return nil
	}
	top, bottom := hexColour(spec.top), hexColour(spec.bottom)
	edge := 1.5 / size
	raw := make([]byte, 0, size*(size*3+1))
	for py := 0; py < size; py++ {
		y := float64(py) / size
		raw = append(raw, 0)
		for px := 0; px < size; px++ {
			x := float64(px) / size
			colour := mix(top, bottom, y)
			for _, s := range spec.shapes {
				if c := coverage(s, x, y, edge); c != 0 {
					colour = mix(colour, hexColour(s.colour), c)
				}
			}
			// A faint deterministic grain so the covers read as printed, not flat.
			grain := float64((px*7919+py*104729)%17-8) * 0.6
			for _, v := range colour {
				raw = append(raw, byte(max(0, min(255, int(v+grain)))))
			}
		}
	}
	var compressed bytes.Buffer
	w, _ := zlib.NewWriterLevel(&compressed, 6)
	_, _ = w.Write(raw)
	_ = w.Close()
	chunk := func(out *bytes.Buffer, tag string, data []byte) {
		_ = binary.Write(out, binary.BigEndian, uint32(len(data)))
		out.WriteString(tag)
		out.Write(data)
		_ = binary.Write(out, binary.BigEndian, crc32.ChecksumIEEE(append([]byte(tag), data...)))
	}
	var png bytes.Buffer
	png.WriteString("\x89PNG\r\n\x1a\n")
	header := make([]byte, 13)
	binary.BigEndian.PutUint32(header[0:], size)
	binary.BigEndian.PutUint32(header[4:], size)
	header[8], header[9] = 8, 2
	chunk(&png, "IHDR", header)
	chunk(&png, "IDAT", compressed.Bytes())
	chunk(&png, "IEND", nil)
	out := png.Bytes()
	artMu.Lock()
	artCache[key] = out
	artMu.Unlock()
	return out
}
