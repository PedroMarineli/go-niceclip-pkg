package media

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func setupMediaTestTree(t *testing.T) (dataDir string, outsideFile string) {
	t.Helper()

	base := t.TempDir()
	dataDir = filepath.Join(base, "data")
	dirs := []string{
		filepath.Join(dataDir, "media"),
		filepath.Join(dataDir, "media", "overlays"),
		filepath.Join(dataDir, "media", "user_assets", "images"),
		filepath.Join(dataDir, "media", "user_assets", "sounds"),
		filepath.Join(dataDir, "media", "nested"),
		filepath.Join(dataDir, "exports"),
		filepath.Join(dataDir, "cache"),
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatalf("falha ao criar diretório %s: %v", d, err)
		}
	}

	// Arquivo sensível fora do DataDir para provar bloqueio real contra arquivos existentes
	outsideFile = filepath.Join(base, "secret.txt")
	if err := os.WriteFile(outsideFile, []byte("TOP_SECRET_DATA"), 0600); err != nil {
		t.Fatalf("falha ao criar arquivo externo: %v", err)
	}

	files := map[string]string{
		filepath.Join(dataDir, "media", "video.mp4"):                         "video-bytes",
		filepath.Join(dataDir, "media", "my video.mp4"):                      "spaced-video-bytes",
		filepath.Join(dataDir, "media", "100%_win.mp4"):                      "percent-video-bytes",
		filepath.Join(dataDir, "media", "overlays", "overlay_1.png"):         "png-bytes",
		filepath.Join(dataDir, "media", "user_assets", "images", "logo.png"): "logo-bytes",
		filepath.Join(dataDir, "media", "user_assets", "sounds", "fx.mp3"):   "mp3-bytes",
		filepath.Join(dataDir, "media", "nested", "registered_clip.mp4"):     "nested-video-bytes",
		filepath.Join(dataDir, "exports", "niceclip_01.mp4"):                 "export-bytes",
		filepath.Join(dataDir, "cache", "cached_abc.mp4"):                    "cache-bytes",
	}
	for p, content := range files {
		if err := os.WriteFile(p, []byte(content), 0644); err != nil {
			t.Fatalf("falha ao criar arquivo de teste %s: %v", p, err)
		}
	}

	return dataDir, outsideFile
}

func TestFindPublicMediaFile_AllowsValidFiles(t *testing.T) {
	dataDir, _ := setupMediaTestTree(t)

	// Symlink interno legítimo dentro de DataDir/media
	internalLink := filepath.Join(dataDir, "media", "internal_alias.mp4")
	if err := os.Symlink(filepath.Join(dataDir, "media", "video.mp4"), internalLink); err != nil {
		t.Fatalf("falha ao criar symlink interno: %v", err)
	}

	cases := []struct {
		name     string
		input    string
		wantBase string
	}{
		{name: "media root", input: "video.mp4", wantBase: "video.mp4"},
		{name: "filename with space", input: "my video.mp4", wantBase: "my video.mp4"},
		{name: "url encoded space", input: "my%20video.mp4", wantBase: "my video.mp4"},
		{name: "literal percent in filename", input: "100%_win.mp4", wantBase: "100%_win.mp4"},
		{name: "overlay nested path", input: "overlays/overlay_1.png", wantBase: "overlay_1.png"},
		{name: "user asset image", input: "user_assets/images/logo.png", wantBase: "logo.png"},
		{name: "user asset sound", input: "user_assets/sounds/fx.mp3", wantBase: "fx.mp3"},
		{name: "exports dir", input: "niceclip_01.mp4", wantBase: "niceclip_01.mp4"},
		{name: "cache dir", input: "cached_abc.mp4", wantBase: "cached_abc.mp4"},
		{name: "internal symlink inside root", input: "internal_alias.mp4", wantBase: "video.mp4"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := FindPublicMediaFile(tc.input, dataDir, nil)
			if err != nil {
				t.Fatalf("esperava sucesso para %q, obteve erro: %v", tc.input, err)
			}
			if filepath.Base(got) != tc.wantBase {
				t.Fatalf("esperava base %q, obteve %q (%s)", tc.wantBase, filepath.Base(got), got)
			}
		})
	}
}

func TestFindPublicMediaFile_BlocksTraversalAndAbsolutePaths(t *testing.T) {
	dataDir, outsideFile := setupMediaTestTree(t)

	attackPayloads := []struct {
		name  string
		input string
	}{
		{name: "absolute /etc/passwd", input: "/etc/passwd"},
		{name: "percent-encoded /etc/passwd", input: "%2Fetc%2Fpasswd"},
		{name: "lowercase percent-encoded /etc/passwd", input: "%2fetc%2fpasswd"},
		{name: "double-encoded /etc/passwd", input: "%252Fetc%252Fpasswd"},
		{name: "absolute existing outside file", input: outsideFile},
		{name: "parent traversal slash", input: "../"},
		{name: "parent traversal to secret", input: "../../secret.txt"},
		{name: "encoded parent traversal ..%2F", input: "..%2F"},
		{name: "encoded parent traversal to secret", input: "..%2F..%2Fsecret.txt"},
		{name: "double-encoded parent traversal", input: "..%252F..%252Fsecret.txt"},
		{name: "fully encoded dots and slash", input: "%2e%2e%2f%2e%2e%2fsecret.txt"},
		{name: "double-encoded dots and slash", input: "%252e%252e%252fsecret.txt"},
		{name: "backslash traversal", input: `..\..\secret.txt`},
		{name: "encoded backslash traversal", input: "..%5C..%5Csecret.txt"},
		{name: "nested dotdot escape", input: "overlays/../../../secret.txt"},
		{name: "null byte literal", input: "video.mp4\x00.png"},
		{name: "null byte percent-encoded", input: "video.mp4%00.png"},
		{name: "windows drive path", input: `C:\Windows\win.ini`},
		{name: "empty path", input: ""},
		{name: "dot path", input: "."},
		{name: "root slash", input: "/"},
	}

	for _, tc := range attackPayloads {
		t.Run(tc.name, func(t *testing.T) {
			got, err := FindPublicMediaFile(tc.input, dataDir, []string{outsideFile})
			if !errors.Is(err, ErrInvalidMediaPath) {
				t.Fatalf("esperava ErrInvalidMediaPath para payload %q, obteve path=%q err=%v", tc.input, got, err)
			}
			if got != "" {
				t.Fatalf("esperava caminho vazio para payload %q, obteve %q", tc.input, got)
			}
		})
	}
}

func TestFindPublicMediaFile_BlocksExternalSymlinks(t *testing.T) {
	dataDir, outsideFile := setupMediaTestTree(t)
	outsideDir := filepath.Dir(outsideFile)

	// 1. Symlink de arquivo apontando para arquivo fora do DataDir
	evilFileLink := filepath.Join(dataDir, "media", "evil_link.mp4")
	if err := os.Symlink(outsideFile, evilFileLink); err != nil {
		t.Fatalf("falha ao criar symlink de arquivo externo: %v", err)
	}

	// 2. Symlink de arquivo apontando para /etc/passwd (caso exista)
	etcLink := filepath.Join(dataDir, "media", "etc_passwd_link.mp4")
	if err := os.Symlink("/etc/passwd", etcLink); err != nil {
		t.Fatalf("falha ao criar symlink para /etc/passwd: %v", err)
	}

	// 3. Symlink de diretório apontando para diretório pai externo
	evilDirLink := filepath.Join(dataDir, "media", "evil_dir")
	if err := os.Symlink(outsideDir, evilDirLink); err != nil {
		t.Fatalf("falha ao criar symlink de diretório externo: %v", err)
	}

	// 4. Symlink quebrado apontando para fora
	brokenLink := filepath.Join(dataDir, "media", "broken_link.mp4")
	if err := os.Symlink(filepath.Join(outsideDir, "does_not_exist.txt"), brokenLink); err != nil {
		t.Fatalf("falha ao criar symlink quebrado: %v", err)
	}

	cases := []string{
		"evil_link.mp4",
		"etc_passwd_link.mp4",
		"evil_dir/secret.txt",
		"broken_link.mp4",
	}

	for _, payload := range cases {
		t.Run(payload, func(t *testing.T) {
			got, err := FindPublicMediaFile(payload, dataDir, nil)
			if !errors.Is(err, ErrInvalidMediaPath) {
				t.Fatalf("esperava ErrInvalidMediaPath para symlink externo %q, obteve path=%q err=%v", payload, got, err)
			}
			if got != "" {
				t.Fatalf("esperava caminho vazio para symlink externo %q, obteve %q", payload, got)
			}
		})
	}
}

func TestFindPublicMediaFile_ExtraPathsStayConfined(t *testing.T) {
	dataDir, outsideFile := setupMediaTestTree(t)
	nestedAllowed := filepath.Join(dataDir, "media", "nested", "registered_clip.mp4")

	// extraPaths apontando para fora do DataDir NÃO pode ser servido via HTTP público
	got, err := FindPublicMediaFile("secret.txt", dataDir, []string{outsideFile})
	if !errors.Is(err, ErrMediaNotFound) || got != "" {
		t.Fatalf("extraPaths externo não pode ser resolvido em rota pública: path=%q err=%v", got, err)
	}

	// extraPaths apontando para arquivo dentro de DataDir/media continua funcionando
	got, err = FindPublicMediaFile("registered_clip.mp4", dataDir, []string{nestedAllowed})
	if err != nil {
		t.Fatalf("esperava resolver extraPath interno permitido, obteve erro: %v", err)
	}
	if filepath.Base(got) != "registered_clip.mp4" {
		t.Fatalf("esperava registered_clip.mp4, obteve %q", got)
	}
}

func TestFindPublicMediaFile_NotFound(t *testing.T) {
	dataDir, _ := setupMediaTestTree(t)

	got, err := FindPublicMediaFile("inexistente.mp4", dataDir, nil)
	if !errors.Is(err, ErrMediaNotFound) || got != "" {
		t.Fatalf("esperava ErrMediaNotFound, obteve path=%q err=%v", got, err)
	}
}

func TestFindMediaFile_InternalLookupPreserved(t *testing.T) {
	dataDir, outsideFile := setupMediaTestTree(t)

	// Chamadores internos (ex: go-niceclip-ingest) ainda podem resolver caminhos absolutos locais
	got := FindMediaFile(outsideFile, dataDir, nil)
	if got == "" {
		t.Fatalf("esperava FindMediaFile interno resolver caminho direto %q", outsideFile)
	}

	// Chamadores internos (ex: go-niceclip-render) ainda resolvem arquivos em DataDir/media por basename
	got = FindMediaFile("video.mp4", dataDir, nil)
	if filepath.Base(got) != "video.mp4" {
		t.Fatalf("esperava video.mp4, obteve %q", got)
	}

	// Caractere nulo deve continuar rejeitado mesmo no lookup interno
	if got := FindMediaFile("video.mp4\x00.png", dataDir, nil); got != "" {
		t.Fatalf("esperava vazio para caractere nulo, obteve %q", got)
	}
}
