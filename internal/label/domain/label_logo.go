package domain

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/draw"
	_ "image/jpeg" // decodifica logos JPEG
	"image/png"
	"strings"
)

const (
	maxLogoBytes  = 1 << 20 // 1 MB já decodificado
	maxLogoPixels = 2000    // por lado
	pngPrefix     = "data:image/png;base64,"
	jpegPrefix    = "data:image/jpeg;base64,"
)

// ParseLogo lê a data URL enviada e devolve um PNG de 8 bits, o formato que o
// gerador de PDF aceita. Reencodar também descarta metadados e arquivos que só
// fingem ser imagem. Vazio = sem logo.
func ParseLogo(dataURL string) ([]byte, error) {
	if dataURL == "" {
		return nil, nil
	}

	encoded, ok := strings.CutPrefix(dataURL, pngPrefix)
	if !ok {
		if encoded, ok = strings.CutPrefix(dataURL, jpegPrefix); !ok {
			return nil, invalid("o logo deve ser uma imagem PNG ou JPEG")
		}
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, invalid("não foi possível ler a imagem do logo")
	}
	if len(raw) > maxLogoBytes {
		return nil, invalid("o logo deve ter no máximo 1 MB")
	}

	// Confere as dimensões antes de decodificar, para não alocar uma imagem enorme
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, invalid("não foi possível ler a imagem do logo")
	}
	if cfg.Width > maxLogoPixels || cfg.Height > maxLogoPixels {
		return nil, invalid("o logo deve ter no máximo %d x %d pixels", maxLogoPixels, maxLogoPixels)
	}
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, invalid("não foi possível ler a imagem do logo")
	}

	dst := image.NewNRGBA(image.Rect(0, 0, cfg.Width, cfg.Height))
	draw.Draw(dst, dst.Bounds(), src, src.Bounds().Min, draw.Src)

	var out bytes.Buffer
	if err := png.Encode(&out, dst); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// LogoDataURL é o inverso de ParseLogo
func LogoDataURL(logo []byte) string {
	if len(logo) == 0 {
		return ""
	}
	return pngPrefix + base64.StdEncoding.EncodeToString(logo)
}
