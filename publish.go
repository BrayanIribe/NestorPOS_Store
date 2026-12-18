//go:build ignore

// publish.go — compila nstore para los nodos (linux/amd64) y publica la versión
// en nfact, de donde salen las instalaciones nuevas y «Actualizar» en Tiendas.
//
//	go run publish.go                  # compila y sube
//	go run publish.go -notas "…"       # con nota de la versión
//	go run publish.go -solo-compilar   # deja dist/nstore-linux-amd64 y no sube
//
// La versión es el commit corto (+ «-dirty» si hay cambios sin commit, y entonces
// pide confirmación). Credenciales: NESTOR_DEPLOY_USER / NESTOR_DEPLOY_PASS /
// NESTOR_DEPLOY_URL del entorno, de ./.env o de ../NestorPOS_Backend/.env (la
// misma cuenta de despliegue que deploy.go de npos).
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const defaultEndpoint = "https://pos-api.tecpyme.mx"

func main() {
	notas := flag.String("notas", "", "nota de la versión (se ve en Tiendas)")
	soloCompilar := flag.Bool("solo-compilar", false, "compila y no sube")
	flag.Parse()

	build := strings.TrimSpace(run("git", "rev-parse", "--short", "HEAD"))
	if strings.TrimSpace(run("git", "status", "--porcelain", "--", "src", "go.mod", "go.sum")) != "" {
		build += "-dirty"
		if !*soloCompilar && !confirm("Hay cambios sin commit en src/: la versión saldrá como "+build+". ¿Publicar así? [s/N] ") {
			fmt.Println("Cancelado.")
			os.Exit(1)
		}
	}

	out := filepath.Join("dist", "nstore-linux-amd64")
	fmt.Printf("Compilando nstore %s (linux/amd64)…\n", build)
	cmd := exec.Command("go", "build", "-trimpath", "-ldflags", "-s -w -X main.build="+build, "-o", out, "./src")
	cmd.Env = append(os.Environ(), "GOOS=linux", "GOARCH=amd64", "CGO_ENABLED=0")
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		fail("compilar: %v", err)
	}
	fi, _ := os.Stat(out)
	fmt.Printf("Listo: %s (%.1f MB)\n", out, float64(fi.Size())/1e6)
	if *soloCompilar {
		return
	}

	loadEnv(".env")
	loadEnv(filepath.Join("..", "NestorPOS_Backend", ".env"))
	endpoint := strings.TrimRight(envOr("NESTOR_DEPLOY_URL", defaultEndpoint), "/")
	user, pass := os.Getenv("NESTOR_DEPLOY_USER"), os.Getenv("NESTOR_DEPLOY_PASS")
	if user == "" || pass == "" {
		fail("faltan NESTOR_DEPLOY_USER / NESTOR_DEPLOY_PASS")
	}
	token := login(endpoint, user, pass)
	checkEndpoint(endpoint, token)

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("build", build)
	_ = mw.WriteField("notes", *notas)
	fw, _ := mw.CreateFormFile("binary", "nstore-linux-amd64")
	f, err := os.Open(out)
	if err != nil {
		fail("%v", err)
	}
	io.Copy(fw, f)
	f.Close()
	mw.Close()

	fmt.Printf("Subiendo a %s…\n", endpoint)
	req, _ := http.NewRequest("POST", endpoint+"/panel/v1/admin/tiendas/version", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := (&http.Client{Timeout: 10 * time.Minute}).Do(req)
	if err != nil {
		fail("subir: %v", err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		fail("nfact respondió %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	fmt.Printf("Versión %s publicada. Actualiza las tiendas desde el panel: Tiendas › Actualizar.\n", build)
}

func login(endpoint, user, pass string) string {
	body, _ := json.Marshal(map[string]string{"email": user, "password": pass})
	resp, err := http.Post(endpoint+"/panel/v1/auth/login", "application/json", bytes.NewReader(body))
	if err != nil {
		fail("login: %v", err)
	}
	defer resp.Body.Close()
	var lr struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
		Message string `json:"message"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&lr)
	if resp.StatusCode != 200 || lr.Data.Token == "" {
		fail("login (%d): %s", resp.StatusCode, lr.Message)
	}
	return lr.Data.Token
}

// checkEndpoint — antes de subir 20 MB, que nfact tenga la ruta de versiones. Un
// nfact anterior contesta sin leer el cuerpo y Apache/Cloudflare lo vuelven un
// 502 que no dice nada.
func checkEndpoint(endpoint, token string) {
	req, _ := http.NewRequest("GET", endpoint+"/panel/v1/admin/tiendas/version", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		fail("nfact no responde: %v", err)
	}
	defer resp.Body.Close()
	var out struct {
		OK   bool `json:"ok"`
		Data struct {
			Available *bool `json:"available"`
		} `json:"data"`
		Message string `json:"message"`
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	// 403 = la ruta existe pero el usuario (rol despliegue) no puede LEERLA en un
	// nfact anterior a 48c55c3+1; subir (POST) sí le está permitido.
	if resp.StatusCode == http.StatusForbidden {
		fmt.Println("   (nfact no deja leer la versión a este usuario; se sube de todos modos)")
		return
	}
	if json.Unmarshal(b, &out) != nil || !out.OK || out.Data.Available == nil {
		fail("nfact (%s) no tiene la ruta de versiones de tiendas (HTTP %d %s): despliega nfact con el commit 8d30f0f o posterior y vuelve a correr",
			endpoint, resp.StatusCode, strings.TrimSpace(out.Message))
	}
}

func run(name string, args ...string) string {
	out, err := exec.Command(name, args...).Output()
	if err != nil {
		fail("%s %v: %v", name, args, err)
	}
	return string(out)
}

// loadEnv — KEY=VALUE simples; lo que ya está en el entorno gana.
func loadEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(strings.TrimPrefix(k, "export ")), strings.Trim(strings.TrimSpace(v), `"'`)
		if _, set := os.LookupEnv(k); !set {
			os.Setenv(k, v)
		}
	}
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func confirm(q string) bool {
	fmt.Print(q)
	r, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	r = strings.ToLower(strings.TrimSpace(r))
	return r == "s" || r == "si" || r == "sí"
}

func fail(f string, a ...any) {
	fmt.Fprintf(os.Stderr, "Error: "+f+"\n", a...)
	os.Exit(1)
}
