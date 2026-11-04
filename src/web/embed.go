// Package web embebe plantillas, temas y archivos estáticos en el binario: el
// despliegue es un solo ejecutable, como Health.
package web

import (
	"crypto/sha1"
	"embed"
	"encoding/hex"
	"io/fs"
	"sync"
)

//go:embed templates themes static
var FS embed.FS

var (
	verOnce sync.Once
	ver     string
)

// Version: huella de los archivos estáticos. Va en ?v= de cada CSS/JS para que un
// despliegue nuevo invalide la caché del navegador (los estáticos se sirven con
// caché de 30 días) sin acordarse de subir un número a mano.
func Version() string {
	verOnce.Do(func() {
		h := sha1.New()
		_ = fs.WalkDir(FS, "static", func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				b, _ := fs.ReadFile(FS, p)
				h.Write([]byte(p))
				h.Write(b)
			}
			return nil
		})
		ver = hex.EncodeToString(h.Sum(nil))[:10]
	})
	return ver
}
