// Package media implementa a resolução defensiva de arquivos de vídeo/áudio/imagem,
// leitura de duração via ffprobe e streaming HTTP 206 Partial Content (Range Seeking).
package media

import (
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

var (
	durationCache sync.Map
	rangeRegex    = regexp.MustCompile(`bytes=(\d+)-(\d*)`)
)

// GetMediaDuration retorna a duração em segundos de um arquivo de mídia usando ffprobe com cache.
func GetMediaDuration(filePath string) *float64 {
	abs, err := filepath.Abs(filePath)
	if err == nil {
		filePath = abs
	}
	if val, ok := durationCache.Load(filePath); ok {
		d := val.(float64)
		return &d
	}

	cmd := exec.Command("ffprobe",
		"-v", "error",
		"-show_entries", "format=duration",
		"-of", "default=noprint_wrappers=1:nokey=1",
		filePath,
	)
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	str := strings.TrimSpace(string(out))
	if str == "" {
		return nil
	}
	dur, err := strconv.ParseFloat(str, 64)
	if err != nil {
		return nil
	}
	dur = float64(int(dur*100+0.5)) / 100.0
	durationCache.Store(filePath, dur)
	return &dur
}

// CleanBaseName extrai o nome do arquivo normalizando barras invertidas do Windows (\)
// mesmo quando executado dentro de containers Linux.
func CleanBaseName(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	if u, err := url.PathUnescape(p); err == nil {
		p = u
	}
	p = strings.ReplaceAll(p, "\\", "/")
	if idx := strings.LastIndex(p, "/"); idx >= 0 {
		p = p[idx+1:]
	}
	return strings.TrimSpace(p)
}

// FindMediaFile localiza arquivos de vídeo, som ou imagem nos diretórios de dados e volumes do host.
func FindMediaFile(filename string, dataDir string, extraPaths []string) string {
	decoded, err := url.PathUnescape(filename)
	if err != nil {
		decoded = filename
	}
	decoded = strings.TrimSpace(decoded)
	normalized := strings.ReplaceAll(decoded, "\\", "/")

	// 1. Caminho direto
	for _, direct := range []string{decoded, normalized} {
		if direct == "" {
			continue
		}
		if info, err := os.Stat(direct); err == nil && !info.IsDir() {
			if abs, err := filepath.Abs(direct); err == nil {
				return abs
			}
			return direct
		}
	}

	mediaDir := filepath.Join(dataDir, "media")
	exportsDir := filepath.Join(dataDir, "exports")
	cacheDir := filepath.Join(dataDir, "cache")

	candidateDirs := []string{
		mediaDir,
		exportsDir,
		filepath.Join(mediaDir, "user_assets", "images"),
		filepath.Join(mediaDir, "user_assets", "sounds"),
		filepath.Join(mediaDir, "overlays"),
		cacheDir,
		"/host_videos",
	}
	if envExtra := os.Getenv("EXTRA_MEDIA_DIRS"); envExtra != "" {
		for _, d := range strings.Split(envExtra, ",") {
			if trimmed := strings.TrimSpace(d); trimmed != "" {
				candidateDirs = append(candidateDirs, trimmed)
			}
		}
	}

	baseName := CleanBaseName(decoded)
	for _, dir := range candidateDirs {
		if normalized != "" && !strings.Contains(normalized, ":") {
			cand := filepath.Join(dir, normalized)
			if info, err := os.Stat(cand); err == nil && !info.IsDir() {
				if abs, err := filepath.Abs(cand); err == nil {
					return abs
				}
				return cand
			}
		}
		if baseName != "" {
			candBase := filepath.Join(dir, baseName)
			if info, err := os.Stat(candBase); err == nil && !info.IsDir() {
				if abs, err := filepath.Abs(candBase); err == nil {
					return abs
				}
				return candBase
			}
		}
	}

	// 2. Busca nos caminhos extras registrados em Jobs / Clips
	cleanTarget := strings.ToLower(baseName)
	cleanStem := strings.TrimSuffix(cleanTarget, filepath.Ext(cleanTarget))
	for _, p := range extraPaths {
		if p == "" {
			continue
		}
		pBase := strings.ToLower(CleanBaseName(p))
		pStem := strings.TrimSuffix(pBase, filepath.Ext(pBase))
		if pBase == cleanTarget || (cleanStem != "" && pStem == cleanStem) {
			if info, err := os.Stat(p); err == nil && !info.IsDir() {
				if abs, err := filepath.Abs(p); err == nil {
					return abs
				}
				return p
			}
			for _, dir := range []string{mediaDir, "/host_videos"} {
				cand := filepath.Join(dir, CleanBaseName(p))
				if info, err := os.Stat(cand); err == nil && !info.IsDir() {
					return cand
				}
			}
		}
	}

	// 3. Fallback dinâmico: caso um vídeo legado cached_*.mp4 tenha sido limpo do cache,
	// seleciona dinamicamente o primeiro vídeo disponível em mediaDir ou /host_videos.
	if strings.HasPrefix(cleanTarget, "cached_") || strings.HasSuffix(cleanTarget, ".mp4") || strings.HasSuffix(cleanTarget, ".mov") {
		for _, dir := range []string{mediaDir, "/host_videos"} {
			if entries, err := os.ReadDir(dir); err == nil {
				for _, e := range entries {
					low := strings.ToLower(e.Name())
					if !e.IsDir() && (strings.HasSuffix(low, ".mp4") || strings.HasSuffix(low, ".mov") || strings.HasSuffix(low, ".mkv") || strings.HasSuffix(low, ".webm")) {
						return filepath.Join(dir, e.Name())
					}
				}
			}
		}
	}

	return ""
}

// StreamVideoFile serve mídia com suporte completo a HTTP 206 Partial Content, HEAD, OPTIONS e CORS.
func StreamVideoFile(w http.ResponseWriter, r *http.Request, filePath string) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, HEAD, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "*")
	w.Header().Set("Access-Control-Expose-Headers", "Content-Range, Accept-Ranges, Content-Length")

	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}

	info, err := os.Stat(filePath)
	if err != nil || info.IsDir() {
		http.Error(w, fmt.Sprintf(`{"detail":"Arquivo não encontrado: %s"}`, filepath.Base(filePath)), http.StatusNotFound)
		return
	}

	fileSize := info.Size()
	ext := strings.ToLower(filepath.Ext(filePath))
	contentType := mime.TypeByExtension(ext)
	if ext == ".mov" || ext == ".mp4" || ext == ".m4v" {
		// Garante reprodução nativa H.264/AAC na tag <video> do Chrome/Edge mesmo em container .mov
		contentType = "video/mp4"
	} else if contentType == "" {
		switch ext {
		case ".webm":
			contentType = "video/webm"
		case ".mkv":
			contentType = "video/x-matroska"
		case ".wav":
			contentType = "audio/wav"
		case ".mp3":
			contentType = "audio/mpeg"
		case ".png":
			contentType = "image/png"
		case ".jpg", ".jpeg":
			contentType = "image/jpeg"
		default:
			contentType = "video/mp4"
		}
	}

	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Content-Type", contentType)

	if r.Method == http.MethodHead {
		w.Header().Set("Content-Length", strconv.FormatInt(fileSize, 10))
		w.WriteHeader(http.StatusOK)
		return
	}

	f, err := os.Open(filePath)
	if err != nil {
		http.Error(w, `{"detail":"Falha ao abrir arquivo de mídia"}`, http.StatusInternalServerError)
		return
	}
	defer f.Close()

	rangeHeader := strings.TrimSpace(r.Header.Get("Range"))
	if rangeHeader != "" {
		matches := rangeRegex.FindStringSubmatch(rangeHeader)
		var start, end int64 = 0, fileSize - 1
		if len(matches) == 3 {
			if s, err := strconv.ParseInt(matches[1], 10, 64); err == nil {
				start = s
			}
			if matches[2] != "" {
				if e, err := strconv.ParseInt(matches[2], 10, 64); err == nil {
					end = e
				}
			}
		}
		if start < 0 {
			start = 0
		}
		if start >= fileSize {
			start = fileSize - 1
		}
		if end < start {
			end = start
		}
		if end >= fileSize {
			end = fileSize - 1
		}

		contentLength := (end - start) + 1
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, fileSize))
		w.Header().Set("Content-Length", strconv.FormatInt(contentLength, 10))
		w.WriteHeader(http.StatusPartialContent)

		_, _ = f.Seek(start, io.SeekStart)
		_, _ = io.CopyN(w, f, contentLength)
		return
	}

	w.Header().Set("Content-Length", strconv.FormatInt(fileSize, 10))
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, f)
}

