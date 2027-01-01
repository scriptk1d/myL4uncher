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

// ExtractText runs local OCR on img using tesseract or native OS OCR fallback (Windows 10+ WinRT OCR).
func ExtractText(ctx context.Context, img image.Image, lang string) (ExtractResult, error) {
	if img == nil {
		return ExtractResult{}, errors.New("no image to extract text from")
	}
	tmp := filepath.Join(os.TempDir(), fmt.Sprintf("myl4uncher-ocr-%d.png", os.Getpid()))
	data, err := EncodePNG(img)
	if err != nil {
		return ExtractResult{}, err
	}
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return ExtractResult{}, err
	}
	defer os.Remove(tmp)

	if bin, err := exec.LookPath("tesseract"); err == nil {
		args := []string{tmp, "stdout"}
		if strings.TrimSpace(lang) != "" {
			args = append(args, "-l", strings.TrimSpace(lang))
		}
		out, err := exec.CommandContext(ctx, bin, args...).Output()
		if err != nil && strings.TrimSpace(lang) != "" {
			// Retry with default language if requested pack is not installed.
			out, err = exec.CommandContext(ctx, bin, tmp, "stdout").Output()
		}
		if err == nil {
			return ExtractResult{
				Text:   strings.TrimSpace(string(out)),
				Engine: "tesseract",
			}, nil
		}
	}

	// Windows 10+ built-in WinRT OCR engine fallback (zero external dependencies).
	if ps, err := exec.LookPath("powershell"); err == nil {
		escaped := strings.ReplaceAll(tmp, "'", "''")
		script := fmt.Sprintf(`
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Runtime.WindowsRuntime
$null = [Windows.Storage.StorageFile, Windows.Storage, ContentType=WindowsRuntime]
$null = [Windows.Graphics.Imaging.BitmapDecoder, Windows.Graphics.Imaging, ContentType=WindowsRuntime]
$null = [Windows.Media.Ocr.OcrEngine, Windows.Foundation, ContentType=WindowsRuntime]
function Await($WinRtTask, $ResultType) {
  $asTask = ([System.WindowsRuntimeSystemExtensions].GetMethods() | ? { $_.Name -eq 'AsTask' -and $_.GetParameters().Count -eq 1 -and $_.GetParameters()[0].ParameterType.Name -eq 'IAsyncOperation`+"`"+`1' })[0].MakeGenericMethod($ResultType)
  $t = $asTask.Invoke($null, @($WinRtTask))
  $t.Wait() | Out-Null
  return $t.Result
}
$file = Await ([Windows.Storage.StorageFile]::GetFileFromPathAsync('%s')) ([Windows.Storage.StorageFile])
$stream = Await ($file.OpenAsync([Windows.Storage.FileAccessMode]::Read)) ([Windows.Storage.Streams.IRandomAccessStream])
$decoder = Await ([Windows.Graphics.Imaging.BitmapDecoder]::CreateAsync($stream)) ([Windows.Graphics.Imaging.BitmapDecoder])
$bmp = Await ($decoder.GetSoftwareBitmapAsync()) ([Windows.Graphics.Imaging.SoftwareBitmap])
$engine = [Windows.Media.Ocr.OcrEngine]::TryCreateFromUserProfileLanguages()
$res = Await ($engine.RecognizeAsync($bmp)) ([Windows.Media.Ocr.OcrResult])
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
Write-Output $res.Text
`, escaped)
		if out, err := exec.CommandContext(ctx, ps, "-NoProfile", "-NonInteractive", "-Command", script).Output(); err == nil {
			txt := strings.TrimSpace(string(out))
			if txt != "" {
				return ExtractResult{Text: txt, Engine: "winrt-ocr"}, nil
			}
		}
	}

	return ExtractResult{
		Warning: "Install tesseract-ocr to enable offline OCR text extraction",
	}, errors.New("OCR engine unavailable (install tesseract-ocr)")
}

// DecodeBarcode scans img for QR codes or 1D/2D barcodes using zbarimg or python3 cv2/pyzbar fallback.
func DecodeBarcode(ctx context.Context, img image.Image) (ExtractResult, error) {
	if img == nil {
		return ExtractResult{}, errors.New("no image to scan")
	}
	tmp := filepath.Join(os.TempDir(), fmt.Sprintf("myl4uncher-qr-%d.png", os.Getpid()))
	data, err := EncodePNG(img)
	if err != nil {
		return ExtractResult{}, err
	}
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return ExtractResult{}, err
	}
	defer os.Remove(tmp)

	if bin, err := exec.LookPath("zbarimg"); err == nil {
		out, err := exec.CommandContext(ctx, bin, "--quiet", "--raw", tmp).Output()
		if err == nil {
			if text := strings.TrimSpace(string(out)); text != "" {
				return ExtractResult{
					Text:   text,
					Engine: "zbarimg",
				}, nil
			}
		}
		return ExtractResult{}, errors.New("no QR code or barcode detected in image")
	}

	if py, err := exec.LookPath("python3"); err == nil {
		pyScript := `import sys
path = sys.argv[1]
try:
    from PIL import Image
    from pyzbar.pyzbar import decode
    res = [d.data.decode("utf-8", "replace") for d in decode(Image.open(path))]
    if res:
        print("\n".join(res))
        sys.exit(0)
except Exception:
    pass
try:
    import cv2
    img = cv2.imread(path)
    det = cv2.QRCodeDetector()
    val, _, _ = det.detectAndDecode(img)
    if val:
        print(val)
        sys.exit(0)
except Exception:
    pass
sys.exit(1)
`
		if out, err := exec.CommandContext(ctx, py, "-c", pyScript, tmp).Output(); err == nil {
			if text := strings.TrimSpace(string(out)); text != "" {
				return ExtractResult{Text: text, Engine: "python-qr"}, nil
			}
		}
	}

	return ExtractResult{
		Warning: "Install zbar (zbarimg) to enable local QR & barcode decoding",
	}, errors.New("zbarimg decoder not found in PATH")
}

// SendToExternalApp dispatches a saved screenshot file path to a user-configured command template.
// Placeholders "{file}" or "%s" are replaced with imgPath; "{dir}" and "{name}" are also expanded.
// Always invokes the process directly with an argv slice (never shell concatenation).
func SendToExternalApp(ctx context.Context, imgPath, cmdTemplate string) error {
	return SendToExternalAppWithOptions(ctx, imgPath, cmdTemplate, false, false)
}

// SendToExternalAppWithOptions dispatches imgPath to cmdTemplate, optionally waiting for completion
// and removing the temporary file once the external process exits.
func SendToExternalAppWithOptions(ctx context.Context, imgPath, cmdTemplate string, wait, cleanupTemp bool) error {
	if strings.TrimSpace(imgPath) == "" {
		return errors.New("image path is empty")
	}
	parts := splitCommandArgs(strings.TrimSpace(cmdTemplate))
	if len(parts) == 0 {
		return errors.New("external command template is empty")
	}
	dir := filepath.Dir(imgPath)
	name := filepath.Base(imgPath)
	replaced := false
	for i := range parts {
		orig := parts[i]
		p := strings.ReplaceAll(orig, "{file}", imgPath)
		p = strings.ReplaceAll(p, "%s", imgPath)
		p = strings.ReplaceAll(p, "{dir}", dir)
		p = strings.ReplaceAll(p, "{name}", name)
		if p != orig {
			parts[i] = p
			if strings.Contains(orig, "{file}") || strings.Contains(orig, "%s") {
				replaced = true
			}
		}
	}
	if !replaced {
		parts = append(parts, imgPath)
	}
	cmd := exec.CommandContext(ctx, parts[0], parts[1:]...)
	if wait {
		err := cmd.Run()
		if cleanupTemp {
			_ = os.Remove(imgPath)
		}
		return err
	}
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
