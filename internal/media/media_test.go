package media

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"net/url"
	"testing"
	"time"

	"github.com/theYernar/nuri-backend/internal/domain"
)

func makeTestPNG(w, h int, c color.Color) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func TestProcessMomentImageResizesAndFlattensAlpha(t *testing.T) {
	// 2400x1200 fully transparent PNG -> should resize to 1600x800 (full) and 600x300 (thumb) on white background.
	raw := makeTestPNG(2400, 1200, color.NRGBA{R: 0, G: 0, B: 0, A: 0})
	res, err := ProcessMomentImage(raw)
	if err != nil {
		t.Fatalf("ProcessMomentImage failed: %v", err)
	}
	if res.Width != 1600 || res.Height != 800 {
		t.Fatalf("expected 1600x800, got %dx%d", res.Width, res.Height)
	}

	fullImg, err := jpeg.Decode(bytes.NewReader(res.FullJPEG))
	if err != nil {
		t.Fatalf("decode full jpeg: %v", err)
	}
	r, g, b, _ := fullImg.At(10, 10).RGBA()
	// White flattened pixel (allow slight JPEG quantization tolerance).
	if r>>8 < 245 || g>>8 < 245 || b>>8 < 245 {
		t.Fatalf("expected white background after alpha flatten, got RGB(%d,%d,%d)", r>>8, g>>8, b>>8)
	}

	thumbImg, err := jpeg.Decode(bytes.NewReader(res.ThumbJPEG))
	if err != nil {
		t.Fatalf("decode thumb jpeg: %v", err)
	}
	tb := thumbImg.Bounds()
	if tb.Dx() != 600 || tb.Dy() != 300 {
		t.Fatalf("expected thumb 600x300, got %dx%d", tb.Dx(), tb.Dy())
	}
}

func TestProcessAvatarImageSquareCrop(t *testing.T) {
	raw := makeTestPNG(800, 400, color.RGBA{R: 255, G: 100, B: 120, A: 255})
	res, err := ProcessAvatarImage(raw)
	if err != nil {
		t.Fatalf("ProcessAvatarImage failed: %v", err)
	}
	img, err := jpeg.Decode(bytes.NewReader(res.JPEG))
	if err != nil {
		t.Fatalf("decode avatar jpeg: %v", err)
	}
	if img.Bounds().Dx() != AvatarSizePx || img.Bounds().Dy() != AvatarSizePx {
		t.Fatalf("expected %dx%d avatar, got %dx%d", AvatarSizePx, AvatarSizePx, img.Bounds().Dx(), img.Bounds().Dy())
	}
}

func TestRejectsUnsupportedMedia(t *testing.T) {
	_, err := ProcessMomentImage([]byte("<html>not an image</html>"))
	appErr, ok := domain.AsAppError(err)
	if !ok || appErr.Code != domain.CodeUnsupportedMedia {
		t.Fatalf("expected UNSUPPORTED_MEDIA, got %v", err)
	}
}

func TestLocalStorageAndPathTraversalProtection(t *testing.T) {
	st, err := NewLocalStorage(t.TempDir())
	if err != nil {
		t.Fatalf("NewLocalStorage: %v", err)
	}
	ctx := context.Background()

	if err := st.Put(ctx, "../escape.jpg", []byte("x")); err == nil {
		t.Fatal("expected path traversal rejection")
	}
	if err := st.Put(ctx, "moments/p1/m1_full.jpg", []byte("hello-jpeg")); err != nil {
		t.Fatalf("Put failed: %v", err)
	}

	rc, size, err := st.Open(ctx, "moments/p1/m1_full.jpg")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	data, _ := io.ReadAll(rc)
	_ = rc.Close()
	if size != int64(len("hello-jpeg")) || string(data) != "hello-jpeg" {
		t.Fatalf("unexpected read content: %q (%d)", data, size)
	}

	files, err := st.ListAll(ctx)
	if err != nil || len(files) != 1 || files[0].Key != "moments/p1/m1_full.jpg" {
		t.Fatalf("unexpected ListAll result: %+v, err=%v", files, err)
	}

	if err := st.Delete(ctx, "moments/p1/m1_full.jpg"); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
	files, _ = st.ListAll(ctx)
	if len(files) != 0 {
		t.Fatalf("expected 0 files after delete, got %d", len(files))
	}
}

func TestSignerSignAndVerify(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	signer := NewSigner("https://api.nuri.app", "super-secret-signing-key-1234", time.Hour)
	signer.now = func() time.Time { return now }

	signed := signer.SignURL("moments/pair1/m1_thumb.jpg")
	u, err := url.Parse(signed)
	if err != nil {
		t.Fatalf("parse signed url: %v", err)
	}
	exp := u.Query().Get("exp")
	sig := u.Query().Get("sig")

	if !signer.Verify("moments/pair1/m1_thumb.jpg", exp, sig) {
		t.Fatal("expected valid signature")
	}
	if signer.Verify("moments/pair1/m2_thumb.jpg", exp, sig) {
		t.Fatal("tampered key should fail verification")
	}
	if signer.Verify("moments/pair1/m1_thumb.jpg", exp, sig+"x") {
		t.Fatal("tampered signature should fail verification")
	}

	// Expire the URL.
	signer.now = func() time.Time { return now.Add(2 * time.Hour) }
	if signer.Verify("moments/pair1/m1_thumb.jpg", exp, sig) {
		t.Fatal("expired signature should fail verification")
	}
}

func TestEncryptedStorageRoundTripAndTamperDetection(t *testing.T) {
	rawDir := t.TempDir()
	local, err := NewLocalStorage(rawDir)
	if err != nil {
		t.Fatalf("NewLocalStorage: %v", err)
	}
	key, err := ParseEncryptionKey("2c6b5df41bae181dc4509890d7b50eacaa60a0bd55de549eef7d9613c67c45b5")
	if err != nil {
		t.Fatalf("ParseEncryptionKey: %v", err)
	}
	enc, err := NewEncryptedStorage(local, key)
	if err != nil {
		t.Fatalf("NewEncryptedStorage: %v", err)
	}

	ctx := context.Background()
	sample := makeTestPNG(64, 64, color.RGBA{R: 255, G: 94, B: 138, A: 255})
	processed, err := ProcessAvatarImage(sample)
	if err != nil {
		t.Fatalf("ProcessAvatarImage: %v", err)
	}

	const keyA = "moments/pair1/m1_full.jpg"
	const keyB = "moments/pair2/m2_full.jpg"

	if err := enc.Put(ctx, keyA, processed.JPEG); err != nil {
		t.Fatalf("encrypted Put failed: %v", err)
	}

	// Raw bytes on disk must be encrypted (must start with NURI1, NOT JPEG magic 0xFF 0xD8).
	rawRC, _, err := local.Open(ctx, keyA)
	if err != nil {
		t.Fatalf("local.Open failed: %v", err)
	}
	rawDiskBytes, _ := io.ReadAll(rawRC)
	_ = rawRC.Close()
	if !bytes.HasPrefix(rawDiskBytes, []byte("NURI1")) {
		t.Fatalf("expected encrypted NURI1 prefix on disk, got %x", rawDiskBytes[:min(8, len(rawDiskBytes))])
	}
	if bytes.Contains(rawDiskBytes, processed.JPEG[:32]) {
		t.Fatal("plaintext JPEG bytes leaked into encrypted blob on disk")
	}

	// Reading through EncryptedStorage returns exact original JPEG.
	decRC, size, err := enc.Open(ctx, keyA)
	if err != nil {
		t.Fatalf("enc.Open failed: %v", err)
	}
	decBytes, _ := io.ReadAll(decRC)
	_ = decRC.Close()
	if size != int64(len(processed.JPEG)) || !bytes.Equal(decBytes, processed.JPEG) {
		t.Fatalf("decrypted bytes mismatch: got %d bytes, want %d", len(decBytes), len(processed.JPEG))
	}

	// Moving encrypted file to another key (AAD mismatch) must fail decryption.
	if err := local.Put(ctx, keyB, rawDiskBytes); err != nil {
		t.Fatalf("local.Put swapped key failed: %v", err)
	}
	if _, _, err := enc.Open(ctx, keyB); err == nil {
		t.Fatal("expected AAD mismatch error when encrypted blob is opened under a different key")
	}

	// Tampering with ciphertext must fail decryption.
	tampered := append([]byte(nil), rawDiskBytes...)
	tampered[len(tampered)-1] ^= 0xFF
	if err := local.Put(ctx, keyA, tampered); err != nil {
		t.Fatalf("local.Put tampered failed: %v", err)
	}
	if _, _, err := enc.Open(ctx, keyA); err == nil {
		t.Fatal("expected error when opening tampered encrypted blob")
	}

	// Legacy unencrypted JPEG written before encryption was enabled still reads cleanly.
	const legacyKey = "moments/pair1/legacy.jpg"
	if err := local.Put(ctx, legacyKey, processed.JPEG); err != nil {
		t.Fatalf("local.Put legacy failed: %v", err)
	}
	legRC, legSize, err := enc.Open(ctx, legacyKey)
	if err != nil {
		t.Fatalf("enc.Open legacy JPEG failed: %v", err)
	}
	legBytes, _ := io.ReadAll(legRC)
	_ = legRC.Close()
	if legSize != int64(len(processed.JPEG)) || !bytes.Equal(legBytes, processed.JPEG) {
		t.Fatal("legacy JPEG fallback mismatch")
	}
}
