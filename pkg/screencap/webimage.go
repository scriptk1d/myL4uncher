package screencap

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	_ "golang.org/x/image/webp"
)

var (
	reHTMLImgSrc = regexp.MustCompile(`(?i)<img[^>]+src=["']([^"']+)["']`)
	reDataImage  = regexp.MustCompile(`^data:image/[a-zA-Z0-9.+-]+;base64,(.+)$`)
)

// ExtractImageURLOrDataURI inspects clipboard text or HTML snippet and returns an image URL
// or base64 data URI if present.
func ExtractImageURLOrDataURI(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(strings.ToLower(s), "data:image/") {
		return s
	}
	if m := reHTMLImgSrc.FindStringSubmatch(s); len(m) == 2 {
		return strings.TrimSpace(m[1])
	}
	if u, err := url.Parse(s); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" {
		lowerPath := strings.ToLower(u.Path)
		for _, ext := range []string{".png", ".jpg", ".jpeg", ".webp", ".gif", ".bmp", ".ico"} {
			if strings.HasSuffix(lowerPath, ext) {
				return s
			}
		}
		// Allow CDN image query links such as format=png/jpg/webp.
		lowerQ := strings.ToLower(u.RawQuery)
		if strings.Contains(lowerQ, "format=png") || strings.Contains(lowerQ, "format=jpg") || strings.Contains(lowerQ, "format=webp") {
			return s
		}
	}
	return ""
}

// DecodeImageBytes decodes PNG, JPEG, GIF, or WebP bytes into a normalized *image.NRGBA.
func DecodeImageBytes(data []byte) (*image.NRGBA, error) {
	if len(data) == 0 {
		return nil, errors.New("empty image bytes")
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return ToNRGBA(src), nil
}

// LoadImageFromFile loads a local image file (PNG/JPEG/GIF/WebP) or resolves a .url internet shortcut.
func LoadImageFromFile(ctx context.Context, path string) (*image.NRGBA, error) {
	clean := strings.TrimSpace(path)
	if clean == "" {
		return nil, errors.New("empty path")
	}
	ext := strings.ToLower(filepath.Ext(clean))
	if ext == ".url" || ext == ".desktop" {
		if raw, err := os.ReadFile(clean); err == nil {
			for _, ln := range strings.Split(string(raw), "\n") {
				t := strings.TrimSpace(ln)
				if strings.HasPrefix(strings.ToUpper(t), "URL=") {
					u := strings.TrimSpace(t[4:])
					if img, err := FetchWebImage(ctx, u); err == nil {
						return img, nil
					}
				}
			}
		}
	}
	switch ext {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp":
		data, err := os.ReadFile(clean)
		if err != nil {
			return nil, err
		}
		return DecodeImageBytes(data)
	default:
		return nil, fmt.Errorf("unsupported image extension %q", ext)
	}
}

// FetchWebImage resolves a data:image/... URI or fetches a remote HTTP/HTTPS image safely.
func FetchWebImage(ctx context.Context, source string) (*image.NRGBA, error) {
	s := strings.TrimSpace(source)
	if s == "" {
		return nil, errors.New("empty web image source")
	}
	if m := reDataImage.FindStringSubmatch(s); len(m) == 2 {
		raw, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(m[1], "\n", ""))
		if err != nil {
			raw, err = base64.RawStdEncoding.DecodeString(strings.ReplaceAll(m[1], "\n", ""))
			if err != nil {
				return nil, fmt.Errorf("decode data uri: %w", err)
			}
		}
		return DecodeImageBytes(raw)
	}

	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New("invalid http/https image URL")
	}

	reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, s, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "myL4uncher/1.0")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("http status %d", resp.StatusCode)
	}
	const maxBytes = 15 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes))
	if err != nil {
		return nil, err
	}
	return DecodeImageBytes(data)
}

// RenderFileCard renders a crisp floating reference card for one or more pinned local files.
func RenderFileCard(paths []string, dark bool) *image.NRGBA {
	if len(paths) == 0 {
		return RenderTextCard("(no files)", dark)
	}
	lines := make([]string, 0, min(len(paths)+2, 16))
	if len(paths) == 1 {
		p := paths[0]
		base := filepath.Base(p)
		infoStr := ""
		if st, err := os.Stat(p); err == nil {
			if st.IsDir() {
				infoStr = " [DIR]"
			} else {
				infoStr = fmt.Sprintf(" (%s)", formatByteSize(st.Size()))
			}
		}
		lines = append(lines, "FILE: "+base+infoStr)
		lines = append(lines, filepath.Dir(p))
		// Include short UTF-8 preview for small text files.
		if st, err := os.Stat(p); err == nil && !st.IsDir() && st.Size() > 0 && st.Size() <= 128*1024 {
			if raw, err := os.ReadFile(p); err == nil && isLikelyText(raw) {
				lines = append(lines, "--------------------------------")
				for i, ln := range strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
					if i >= 10 {
						lines = append(lines, "...")
						break
					}
					if len([]rune(ln)) > 58 {
						ln = string([]rune(ln)[:58]) + "..."
					}
					lines = append(lines, ln)
				}
			}
		}
	} else {
		lines = append(lines, fmt.Sprintf("FILES (%d items)", len(paths)))
		for i, p := range paths {
			if i >= 12 {
				lines = append(lines, fmt.Sprintf("... +%d more", len(paths)-i))
				break
			}
			lines = append(lines, "• "+filepath.Base(p))
		}
	}

	bg := color.NRGBA{R: 24, G: 26, B: 34, A: 255}
	fg := color.NRGBA{R: 236, G: 240, B: 248, A: 255}
	border := color.NRGBA{R: 84, G: 92, B: 112, A: 255}
	if !dark {
		bg = color.NRGBA{R: 250, G: 251, B: 253, A: 255}
		fg = color.NRGBA{R: 28, G: 32, B: 42, A: 255}
		border = color.NRGBA{R: 188, G: 194, B: 208, A: 255}
	}

	joined := strings.Join(lines, "\n")
	tw, th := measureRichText(joined, 1)
	w := max(280, min(640, tw+24))
	h := max(84, min(420, th+20))
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	fillSolid(img, bg)
	for x := 0; x < w; x++ {
		img.SetNRGBA(x, 0, border)
		img.SetNRGBA(x, h-1, border)
	}
	for y := 0; y < h; y++ {
		img.SetNRGBA(0, y, border)
		img.SetNRGBA(w-1, y, border)
	}
	drawRichTextAnnotation(img, Annotation{
		Tool:      ToolText,
		X:         8,
		Y:         6,
		Text:      joined,
		Color:     FromNRGBA(fg),
		FontScale: 1,
	}, fg)
	return img
}

func formatByteSize(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/float64(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/float64(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/float64(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}

func isLikelyText(b []byte) bool {
	limit := min(len(b), 512)
	for i := 0; i < limit; i++ {
		if b[i] == 0 {
			return false
		}
	}
	return true
}
