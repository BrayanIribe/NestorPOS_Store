// Package media guarda imágenes en disco y genera sus variantes.
//
// Las imágenes del POS viven como BLOB base64 en nestor_fs.db y llegan por la cola;
// aquí se decodifican UNA vez, se reescalan a tres tamaños y se sirven como archivos
// estáticos (cacheables por un CDN). Hoy es disco local; un ImageStore de objetos
// (Spaces/S3) es otra implementación del mismo par Save/Delete.
package media

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"

	_ "image/gif"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// Sizes: ancho máximo de cada variante. sm para tarjetas, md para la ficha en
// móvil, lg para la ficha en escritorio / zoom.
var Sizes = map[string]int{"sm": 360, "md": 720, "lg": 1200}

const MaxUploadBytes = 12 << 20

type Store struct{ Dir string }

func New(dir string) *Store { return &Store{Dir: dir} }

func (s *Store) abs(rel string) string { return filepath.Join(s.Dir, filepath.FromSlash(rel)) }

// ProductImageRel es la ruta relativa (y la URL bajo /media/) de una variante.
func ProductImageRel(tenantUUID, productUUID string, version int64, size string) string {
	return fmt.Sprintf("%s/p/%s-%d-%s.jpg", tenantUUID, safe(productUUID), version, size)
}

// Hash del contenido original (idempotencia: la misma imagen no se reprocesa).
func Hash(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// SaveProductImage decodifica, aplana sobre blanco y escribe las tres variantes JPEG.
// Las fotos de producto del POS suelen ser PNG con fondo transparente; en una
// tarjeta blanca da igual y el JPEG pesa 5-10× menos.
func (s *Store) SaveProductImage(tenantUUID, productUUID string, version int64, data []byte) (w, h int, err error) {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return 0, 0, fmt.Errorf("imagen ilegible: %w", err)
	}
	b := img.Bounds()
	w, h = b.Dx(), b.Dy()
	if w < 8 || h < 8 {
		return 0, 0, errors.New("imagen demasiado pequeña")
	}
	flat := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(flat, flat.Bounds(), &image.Uniform{color.White}, image.Point{}, draw.Src)
	draw.Draw(flat, flat.Bounds(), img, b.Min, draw.Over)
	for size, maxW := range Sizes {
		out := resizeTo(flat, maxW)
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, out, &jpeg.Options{Quality: 82}); err != nil {
			return 0, 0, err
		}
		if err := s.write(ProductImageRel(tenantUUID, productUUID, version, size), buf.Bytes()); err != nil {
			return 0, 0, err
		}
	}
	return w, h, nil
}

// DeleteProductImage borra todas las variantes de una versión.
func (s *Store) DeleteProductImage(tenantUUID, productUUID string, version int64) {
	for size := range Sizes {
		_ = os.Remove(s.abs(ProductImageRel(tenantUUID, productUUID, version, size)))
	}
}

// SaveAsset guarda una imagen subida desde el editor (banner, logo, departamento).
// Se re-codifica siempre: así nunca se sirve tal cual un archivo que el navegador
// pudiera interpretar como otra cosa (SVG con script, HTML disfrazado). PNG si
// tiene transparencia (logos), JPEG si no.
func (s *Store) SaveAsset(tenantUUID, kind string, data []byte, maxW int) (rel string, w, h int, err error) {
	if len(data) > MaxUploadBytes {
		return "", 0, 0, errors.New("la imagen pesa más de 12 MB")
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return "", 0, 0, errors.New("formato no soportado (usa JPG, PNG o WebP)")
	}
	out := resizeTo(img, maxW)
	b := out.Bounds()
	hash := Hash(data)[:16]
	var buf bytes.Buffer
	if hasAlpha(out) {
		rel = fmt.Sprintf("%s/a/%s-%s.png", tenantUUID, safe(kind), hash)
		err = png.Encode(&buf, out)
	} else {
		rel = fmt.Sprintf("%s/a/%s-%s.jpg", tenantUUID, safe(kind), hash)
		err = jpeg.Encode(&buf, out, &jpeg.Options{Quality: 85})
	}
	if err != nil {
		return "", 0, 0, err
	}
	return rel, b.Dx(), b.Dy(), s.write(rel, buf.Bytes())
}

// WriteRaw escribe un archivo ya preparado (lo usa el logo del POS, que llega como
// data URL, y el demo).
func (s *Store) WriteRaw(rel string, data []byte) error { return s.write(rel, data) }

func (s *Store) write(rel string, data []byte) error {
	p := s.abs(rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

func resizeTo(src image.Image, maxW int) image.Image {
	b := src.Bounds()
	if maxW <= 0 || b.Dx() <= maxW {
		return src
	}
	nh := b.Dy() * maxW / b.Dx()
	dst := image.NewRGBA(image.Rect(0, 0, maxW, nh))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Over, nil)
	return dst
}

func hasAlpha(img image.Image) bool {
	switch img.(type) {
	case *image.YCbCr, *image.Gray, *image.CMYK:
		return false
	}
	b := img.Bounds()
	step := 1 + b.Dx()*b.Dy()/40000
	i := 0
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			i++
			if i%step != 0 {
				continue
			}
			if _, _, _, a := img.At(x, y).RGBA(); a < 0xffff {
				return true
			}
		}
	}
	return false
}

func safe(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, s)
}
