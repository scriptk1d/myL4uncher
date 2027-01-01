package screencap

import (
	"context"
	"errors"
	"fmt"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// ExtractResult holds text extracted from a screenshot via OCR or barcode/QR decoding.
type ExtractResult struct {
	Text    string
	Engine  string
	Warning string
}

// ExtractText runs local OCR on img using installed platform OCR tools (e.g. tesseract).
func ExtractText(ctx context.Context, img image.Image, lang string) (ExtractResult, error) {
	if img == nil {
		return ExtractResult{}, errors.New("no image to extract text from")
	}
	bin, err := exec.LookPath("tesseract")
	if err != nil {
		return ExtractResult{
			Warning: "Install tesseract-ocr to enable offline OCR text extraction",
		}, errors.New("tesseract OCR engine not found in PATH")
	}
	tmp := filepath.Join(os.TempDir(), "myl4uncher-ocr-input.png")
	data, err := EncodePNG(img)
	if err != nil {
		return ExtractResult{}, err
	}
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return ExtractResult{}, err
	}
	defer os.Remove(tmp)

	args := []string{tmp, "stdout"}
	if strings.TrimSpace(lang) != "" {
		args = append(args, "-l", strings.TrimSpace(lang))
	}
	out, err := exec.CommandContext(ctx, bin, args...).Output()
	if err != nil && strings.TrimSpace(lang) != "" {
		// Retry with default language if requested pack is not installed.
		out, err = exec.CommandContext(ctx, bin, tmp, "stdout").Output()
	}
	if err != nil {
		return ExtractResult{}, fmt.Errorf("ocr failed: %w", err)
	}
	return ExtractResult{
		Text:   strings.TrimSpace(string(out)),
		Engine: "tesseract",
	}, nil
}

// DecodeBarcode scans img for QR codes or 1D/2D barcodes using installed local decoders (zbarimg).
func DecodeBarcode(ctx context.Context, img image.Image) (ExtractResult, error) {
	if img == nil {
		return ExtractResult{}, errors.New("no image to scan")
	}
	bin, err := exec.LookPath("zbarimg")
	if err != nil {
		return ExtractResult{
			Warning: "Install zbar (zbarimg) to enable local QR & barcode decoding",
		}, errors.New("zbarimg decoder not found in PATH")
	}
	tmp := filepath.Join(os.TempDir(), "myl4uncher-qr-input.png")
	data, err := EncodePNG(img)
	if err != nil {
		return ExtractResult{}, err
	}
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return ExtractResult{}, err
	}
	defer os.Remove(tmp)

	out, err := exec.CommandContext(ctx, bin, "--quiet", "--raw", tmp).Output()
	if err != nil {
		return ExtractResult{}, errors.New("no QR code or barcode detected in image")
	}
	text := strings.TrimSpace(string(out))
	if text == "" {
		return ExtractResult{}, errors.New("no QR code or barcode detected in image")
	}
	return ExtractResult{
		Text:   text,
		Engine: "zbarimg",
	}, nil
}

// SendToExternalApp dispatches a saved screenshot file path to a user-configured command template.
// Placeholders "{file}" or "%s" are replaced with imgPath; if neither is present, imgPath is appended.
func SendToExternalApp(ctx context.Context, imgPath, cmdTemplate string) error {
	if strings.TrimSpace(imgPath) == "" {
		return errors.New("image path is empty")
	}
	parts := splitCommandArgs(strings.TrimSpace(cmdTemplate))
	if len(parts) == 0 {
		return errors.New("external command template is empty")
	}
	replaced := false
	for i := range parts {
		if strings.Contains(parts[i], "{file}") {
			parts[i] = strings.ReplaceAll(parts[i], "{file}", imgPath)
			replaced = true
		} else if strings.Contains(parts[i], "%s") {
			parts[i] = strings.ReplaceAll(parts[i], "%s", imgPath)
			replaced = true
		}
	}
	if !replaced {
		parts = append(parts, imgPath)
	}
	cmd := exec.CommandContext(ctx, parts[0], parts[1:]...)
	return cmd.Start()
}

func splitCommandArgs(s string) []string {
	var out []string
	var cur strings.Builder
	inQuote := rune(0)
	for _, r := range s {
		switch {
		case inQuote != 0:
			if r == inQuote {
				inQuote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '"' || r == '\'':
			inQuote = r
		case r == ' ' || r == '\t':
			if cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteRune(r)
		}
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}
