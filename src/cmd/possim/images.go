package main

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"strconv"
	"strings"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gomedium"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// Imágenes sintéticas para el demo: "empaques" con el nombre del producto y banners
// con titular. Sirven para ver las plantillas con un catálogo lleno sin usar fotos de
// terceros. En producción las fotos vienen del POS (o de la app ProductShot).

var fonts = map[string]*opentype.Font{}

func init() {
	for name, ttf := range map[string][]byte{"bold": gobold.TTF, "medium": gomedium.TTF, "regular": goregular.TTF} {
		f, err := opentype.Parse(ttf)
		if err != nil {
			panic(err)
		}
		fonts[name] = f
	}
}

func face(weight string, size float64) font.Face {
	f, _ := opentype.NewFace(fonts[weight], &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull})
	return f
}

func hexColor(c string) color.RGBA {
	c = strings.TrimPrefix(c, "#")
	v, _ := strconv.ParseUint(c, 16, 32)
	return color.RGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 255}
}

func mix(a, b color.RGBA, t float64) color.RGBA {
	l := func(x, y uint8) uint8 { return uint8(float64(x) + (float64(y)-float64(x))*t) }
	return color.RGBA{l(a.R, b.R), l(a.G, b.G), l(a.B, b.B), 255}
}

var white = color.RGBA{255, 255, 255, 255}

// blend pinta un color con alfa sobre el pixel existente.
func blend(img *image.RGBA, x, y int, c color.RGBA, a float64) {
	if !(image.Point{x, y}.In(img.Rect)) || a <= 0 {
		return
	}
	if a > 1 {
		a = 1
	}
	i := img.PixOffset(x, y)
	p := img.Pix[i : i+4 : i+4]
	p[0] = uint8(float64(p[0])*(1-a) + float64(c.R)*a)
	p[1] = uint8(float64(p[1])*(1-a) + float64(c.G)*a)
	p[2] = uint8(float64(p[2])*(1-a) + float64(c.B)*a)
	p[3] = 255
}

// roundRect rellena un rectángulo redondeado con degradado vertical (c1 → c2) y
// bordes suavizados.
func roundRect(img *image.RGBA, r image.Rectangle, rad float64, c1, c2 color.RGBA) {
	h := float64(r.Dy())
	for y := r.Min.Y; y < r.Max.Y; y++ {
		c := mix(c1, c2, float64(y-r.Min.Y)/h)
		for x := r.Min.X; x < r.Max.X; x++ {
			dx := math.Max(math.Max(float64(r.Min.X)+rad-float64(x)-0.5, float64(x)+0.5-(float64(r.Max.X)-rad)), 0)
			dy := math.Max(math.Max(float64(r.Min.Y)+rad-float64(y)-0.5, float64(y)+0.5-(float64(r.Max.Y)-rad)), 0)
			d := math.Hypot(dx, dy) - rad
			blend(img, x, y, c, 0.5-d)
		}
	}
}

func circle(img *image.RGBA, cx, cy, rad float64, c color.RGBA, alpha float64) {
	for y := int(cy - rad - 1); y <= int(cy+rad+1); y++ {
		for x := int(cx - rad - 1); x <= int(cx+rad+1); x++ {
			d := math.Hypot(float64(x)+0.5-cx, float64(y)+0.5-cy) - rad
			blend(img, x, y, c, math.Min(1, 0.5-d)*alpha)
		}
	}
}

// shadow: sombra suave elíptica bajo el empaque.
func shadow(img *image.RGBA, cx, cy, rx, ry float64) {
	for y := int(cy - ry*2); y < int(cy+ry*2); y++ {
		for x := int(cx - rx*1.4); x < int(cx+rx*1.4); x++ {
			d := math.Hypot((float64(x)-cx)/rx, (float64(y)-cy)/ry)
			if d < 1.4 {
				blend(img, x, y, color.RGBA{30, 35, 50, 255}, 0.16*math.Max(0, 1-d/1.4))
			}
		}
	}
}

// wrap parte un texto en renglones que quepan en maxW.
func wrap(f font.Face, s string, maxW int, maxLines int) []string {
	var lines []string
	cur := ""
	for _, w := range strings.Fields(s) {
		try := strings.TrimSpace(cur + " " + w)
		if font.MeasureString(f, try).Ceil() > maxW && cur != "" {
			lines = append(lines, cur)
			cur = w
		} else {
			cur = try
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	if len(lines) > maxLines {
		lines = lines[:maxLines]
		lines[maxLines-1] = strings.TrimRight(lines[maxLines-1], " ,.") + "…"
	}
	return lines
}

func drawText(img *image.RGBA, f font.Face, s string, x, y int, c color.RGBA) {
	d := &font.Drawer{Dst: img, Src: image.NewUniform(c), Face: f, Dot: fixed.P(x, y)}
	d.DrawString(s)
}

func drawCentered(img *image.RGBA, f font.Face, s string, cx, y int, c color.RGBA) {
	w := font.MeasureString(f, s).Ceil()
	drawText(img, f, s, cx-w/2, y, c)
}

// productImage: 720×720 JPEG. Estilos: box (empaque de papelería), jar (dulcería),
// tile (boutique), cafe (cafetería).
func productImage(style, name, dept, base string, seed int) []byte {
	const W = 720
	img := image.NewRGBA(image.Rect(0, 0, W, W))
	bg := white
	if style == "tile" {
		bg = mix(hexColor(base), white, 0.82)
	}
	if style == "cafe" {
		bg = color.RGBA{248, 243, 236, 255}
	}
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = bg.R, bg.G, bg.B, 255
	}
	c := hexColor(base)
	// Variación por producto: corrimiento de tono simple.
	shift := float64(seed%5) * 0.07
	c = mix(c, color.RGBA{20, 20, 30, 255}, shift)
	light := mix(c, white, 0.35)
	short := shortName(name)

	switch style {
	case "tile":
		// Editorial: bloque de color con silueta y nombre en serie fina.
		roundRect(img, image.Rect(120, 90, 600, 560), 4, light, c)
		circle(img, 360, 300, 120, white, 0.22)
		for i, l := range wrap(face("medium", 40), short, 420, 3) {
			drawCentered(img, face("medium", 40), l, 360, 470+i*46-len(short)/40*20, white)
		}
		drawCentered(img, face("regular", 22), strings.ToUpper(dept), 360, 640, mix(c, color.RGBA{0, 0, 0, 255}, 0.3))
	case "cafe":
		circle(img, 360, 400, 250, mix(c, white, 0.82), 1)
		circle(img, 360, 380, 190, c, 1)
		circle(img, 360, 380, 150, light, 0.55)
		lines := wrap(face("bold", 46), short, 420, 3)
		for i, l := range lines {
			drawCentered(img, face("bold", 46), l, 360, 380-(len(lines)-1)*26+i*52+14, white)
		}
	case "jar":
		shadow(img, 360, 640, 210, 22)
		roundRect(img, image.Rect(150, 150, 570, 640), 70, light, c)
		roundRect(img, image.Rect(190, 110, 530, 175), 18, mix(c, color.RGBA{0, 0, 0, 255}, 0.25), mix(c, color.RGBA{0, 0, 0, 255}, 0.4))
		for i := 0; i < 9; i++ {
			circle(img, 200+float64((i*53+seed*17)%330), 210+float64((i*97+seed*31)%120), 18, white, 0.18)
		}
		roundRect(img, image.Rect(185, 360, 535, 560), 24, white, color.RGBA{246, 246, 246, 255})
		lines := wrap(face("bold", 36), short, 320, 3)
		for i, l := range lines {
			drawCentered(img, face("bold", 36), l, 360, 425+i*42-(len(lines)-1)*14, mix(c, color.RGBA{0, 0, 0, 255}, 0.35))
		}
	default: // box
		shadow(img, 360, 650, 230, 24)
		roundRect(img, image.Rect(140, 90, 580, 650), 26, light, c)
		roundRect(img, image.Rect(140, 470, 580, 650), 0, mix(c, color.RGBA{0, 0, 0, 255}, 0.2), mix(c, color.RGBA{0, 0, 0, 255}, 0.3))
		roundRect(img, image.Rect(140, 620, 580, 650), 26, mix(c, color.RGBA{0, 0, 0, 255}, 0.3), mix(c, color.RGBA{0, 0, 0, 255}, 0.3))
		circle(img, 500, 170, 46, white, 0.95)
		drawCentered(img, face("bold", 26), strconv.Itoa(10+seed%90), 500, 180, c)
		lines := wrap(face("bold", 40), short, 380, 4)
		for i, l := range lines {
			drawText(img, face("bold", 40), l, 175, 260+i*48, white)
		}
		drawText(img, face("medium", 24), strings.ToUpper(dept), 175, 560, mix(white, c, 0.15))
	}
	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 88})
	return buf.Bytes()
}

// shortName quita relleno para que el texto del "empaque" sea legible.
func shortName(n string) string {
	for _, cut := range []string{" caja ", " bolsa "} {
		if i := strings.Index(strings.ToLower(n), cut); i > 12 {
			n = n[:i]
		}
	}
	return n
}

// banner: imagen apaisada con degradado, titular, subtítulo y botón.
func banner(w, h int, c1, c2, title, sub, cta string) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	a, b := hexColor(c1), hexColor(c2)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			t := (float64(x)/float64(w))*0.75 + (float64(y)/float64(h))*0.25
			c := mix(a, b, t)
			i := img.PixOffset(x, y)
			img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = c.R, c.G, c.B, 255
		}
	}
	R := float64(h)
	circle(img, float64(w)*0.86, R*0.2, R*0.55, white, 0.10)
	circle(img, float64(w)*0.72, R*1.05, R*0.42, white, 0.08)
	circle(img, float64(w)*0.95, R*0.85, R*0.22, white, 0.12)
	pad := int(float64(h) * 0.12)
	ts := float64(h) * 0.15
	if w < h*2 {
		ts = float64(h) * 0.11
	}
	y := int(float64(h) * 0.42)
	for i, l := range wrap(face("bold", ts), title, int(float64(w)*0.62), 2) {
		drawText(img, face("bold", ts), l, pad, y+i*int(ts*1.1), white)
	}
	if sub != "" {
		ss := ts * 0.42
		drawText(img, face("medium", ss), sub, pad, y+int(ts*1.1)*len(wrap(face("bold", ts), title, int(float64(w)*0.62), 2))+int(ss*0.4), mix(white, a, 0.12))
	}
	if cta != "" {
		cs := ts * 0.36
		tw := font.MeasureString(face("bold", cs), cta).Ceil()
		by := h - pad - int(cs*2.2)
		roundRect(img, image.Rect(pad, by, pad+tw+int(cs*2.4), by+int(cs*2.2)), cs*1.1, white, white)
		drawText(img, face("bold", cs), cta, pad+int(cs*1.2), by+int(cs*1.5), a)
	}
	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90})
	return buf.Bytes()
}

// wordmark: logo de marca ficticia (PNG transparente) para la sección "Marcas".
func wordmark(text, col string) []byte {
	const W, H = 480, 200
	img := image.NewRGBA(image.Rect(0, 0, W, H))
	f := face("bold", 58)
	drawCentered(img, f, text, W/2, 122, hexColor(col))
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

// logoPNG: logo cuadrado del negocio (lo manda el POS por business_branding).
func logoPNG(initials, c1, c2 string) []byte {
	const W = 320
	img := image.NewRGBA(image.Rect(0, 0, W, W))
	roundRect(img, image.Rect(0, 0, W, W), 70, hexColor(c1), mix(hexColor(c1), hexColor(c2), 0.35))
	drawCentered(img, face("bold", 140), initials, W/2, 210, white)
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}
