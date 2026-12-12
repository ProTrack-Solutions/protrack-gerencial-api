package domain

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"testing"
)

func TestDefaultConfigIsValid(t *testing.T) {
	if err := DefaultConfig().Validate(); err != nil {
		t.Fatalf("o modelo padrão deveria ser válido: %v", err)
	}
}

func TestConfigValidate_Rejects(t *testing.T) {
	cases := map[string]func(*Config){
		"papel pequeno":       func(c *Config) { c.Paper.PageWidth = 1 },
		"colunas não cabem":   func(c *Config) { c.Paper.Columns = 6 },
		"linhas não cabem":    func(c *Config) { c.Paper.Rows = 14 },
		"zero colunas":        func(c *Config) { c.Paper.Columns = 0 },
		"margem negativa":     func(c *Config) { c.Paper.MarginTop = -1 },
		"sem campos":          func(c *Config) { c.Elements = nil },
		"campos demais":       func(c *Config) { c.Elements = make([]Element, MaxElements+1) },
		"tipo desconhecido":   func(c *Config) { c.Elements[0].Type = "cost_price" },
		"campo fora":          func(c *Config) { c.Elements[0].X = 10 },
		"campo sem tamanho":   func(c *Config) { c.Elements[0].Width = 0 },
		"fonte zero":          func(c *Config) { c.Elements[0].FontSize = 0 },
		"opacidade inválida":  func(c *Config) { c.Elements[0].Opacity = 1.5 },
		"alinhamento errado":  func(c *Config) { c.Elements[0].Align = "justify" },
		"texto livre extenso": func(c *Config) { c.Elements[1].Text = string(bytes.Repeat([]byte("a"), MaxTextLength+1)) },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			config := DefaultConfig()
			change(&config)
			var invalid *ValidationError
			if err := config.Validate(); !errors.As(err, &invalid) {
				t.Fatalf("esperava ValidationError, obteve %v", err)
			}
		})
	}
}

func TestParseLogo(t *testing.T) {
	img := image.NewNRGBA64(image.Rect(0, 0, 30, 10)) // 16 bits: o fpdf não aceita sem reencodar
	var pngBuf, jpegBuf bytes.Buffer
	_ = png.Encode(&pngBuf, img)
	_ = jpeg.Encode(&jpegBuf, img, nil)

	for name, url := range map[string]string{
		"png":  pngPrefix + base64.StdEncoding.EncodeToString(pngBuf.Bytes()),
		"jpeg": jpegPrefix + base64.StdEncoding.EncodeToString(jpegBuf.Bytes()),
	} {
		logo, err := ParseLogo(url)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(logo))
		if err != nil || cfg.Width != 30 || cfg.Height != 10 {
			t.Fatalf("%s: PNG inesperado %+v %v", name, cfg, err)
		}
	}

	if logo, err := ParseLogo(""); logo != nil || err != nil {
		t.Fatalf("vazio deveria remover o logo, obteve %v %v", logo, err)
	}

	var huge bytes.Buffer
	_ = png.Encode(&huge, image.NewGray(image.Rect(0, 0, maxLogoPixels+1, 1)))
	for name, url := range map[string]string{
		"svg":       "data:image/svg+xml;base64,PHN2Zz4=",
		"não é png": pngPrefix + base64.StdEncoding.EncodeToString([]byte("<html>")),
		"base64":    pngPrefix + "%%%",
		"grande":    pngPrefix + base64.StdEncoding.EncodeToString(huge.Bytes()),
	} {
		var invalid *ValidationError
		if _, err := ParseLogo(url); !errors.As(err, &invalid) {
			t.Errorf("%s: esperava ValidationError, obteve %v", name, err)
		}
	}
}
