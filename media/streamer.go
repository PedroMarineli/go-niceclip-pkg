// Package media implementa a resolução defensiva de arquivos de vídeo/áudio/imagem,
// leitura de duração via ffprobe e streaming HTTP 206 Partial Content (Range Seeking).
package media

import (
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

var (
	durationCache sync.Map
	rangeRegex    = regexp.MustCompile(`bytes=(\d+)-(\d*)`)

	// ErrInvalidMediaPath indica tentativa de path traversal, caractere nulo, caminho absoluto ou symlink externo.
	ErrInvalidMediaPath = errors.New("caminho de mídia inválido")
	// ErrMediaNotFound indica que o arquivo solicitado não existe nos diretórios permitidos.
	ErrMediaNotFound = errors.New("arquivo de mídia não encontrado")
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

func defaultMediaCandidateDirs(dataDir string) []string {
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
	}
	if envExtra := os.Getenv("EXTRA_MEDIA_DIRS"); envExtra != "" {
		for _, d := range strings.Split(envExtra, ",") {
			if trimmed := strings.TrimSpace(d); trimmed != "" {
				candidateDirs = append(candidateDirs, trimmed)
			}
		}
	}
	return candidateDirs
}

func checkUnsafePathSegments(s string) error {
	if strings.ContainsRune(s, '\x00') {
		return ErrInvalidMediaPath
	}
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return ErrInvalidMediaPath
	}
	slash := strings.ReplaceAll(trimmed, "\\", "/")
	if strings.HasPrefix(slash, "/") || filepath.IsAbs(trimmed) || filepath.IsAbs(slash) {
		return ErrInvalidMediaPath
	}
	if strings.Contains(slash, "..") {
		return ErrInvalidMediaPath
	}
	if strings.Contains(slash, ":") {
		return ErrInvalidMediaPath
	}
	return nil
}

func validatePublicRelativePath(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", ErrInvalidMediaPath
	}
	if strings.ContainsRune(raw, '\x00') {
		return "", ErrInvalidMediaPath
	}
	lowerRaw := strings.ToLower(raw)
	if strings.Contains(lowerRaw, "%00") || strings.Contains(lowerRaw, "%2f") || strings.Contains(lowerRaw, "%5c") {
		return "", ErrInvalidMediaPath
	}

	// Decodifica percent-encoding iterativamente para bloquear payloads simples ou duplamente codificados.
	current := raw
	for i := 0; i < 3; i++ {
		if err := checkUnsafePathSegments(current); err != nil {
			return "", err
		}
		unescaped, err := url.PathUnescape(current)
		if err != nil {
			break
		}
		if unescaped == current {
			break
		}
		current = unescaped
	}

	if err := checkUnsafePathSegments(current); err != nil {
		return "", err
	}

	normalized := strings.ReplaceAll(strings.TrimSpace(current), "\\", "/")
	cleaned := path.Clean(normalized)
	if cleaned == "" || cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return "", ErrInvalidMediaPath
	}
	return filepath.FromSlash(cleaned), nil
}

func isStrictlyWithin(rootAbs, targetAbs string) bool {
	rel, err := filepath.Rel(rootAbs, targetAbs)
	if err != nil {
		return false
	}
	if rel == "." || rel == ".." || filepath.IsAbs(rel) {
		return false
	}
	if strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return false
	}
	return true
}

// resolveWithinRoot valida que relPath permanece estritamente contido em rootDir
// usando filepath.Abs, filepath.Rel e filepath.EvalSymlinks (bloqueando symlinks externos).
func resolveWithinRoot(rootDir, relPath string) (string, bool, error) {
	if strings.TrimSpace(rootDir) == "" {
		return "", false, nil
	}
	rootAbs, err := filepath.Abs(rootDir)
	if err != nil {
		return "", false, nil
	}

	candAbs, err := filepath.Abs(filepath.Join(rootAbs, relPath))
	if err != nil {
		return "", false, ErrInvalidMediaPath
	}
	if !isStrictlyWithin(rootAbs, candAbs) {
		return "", false, ErrInvalidMediaPath
	}

	linfo, err := os.Lstat(candAbs)
	if err != nil {
		return "", false, nil
	}

	rootReal, err := filepath.EvalSymlinks(rootAbs)
	if err != nil {
		return "", false, nil
	}
	rootRealAbs, err := filepath.Abs(rootReal)
	if err != nil {
		return "", false, nil
	}

	candReal, err := filepath.EvalSymlinks(candAbs)
	if err != nil {
		if linfo.Mode()&os.ModeSymlink != 0 {
			return "", false, ErrInvalidMediaPath
		}
		return "", false, nil
	}
	candRealAbs, err := filepath.Abs(candReal)
	if err != nil {
		return "", false, ErrInvalidMediaPath
	}

	if !isStrictlyWithin(rootRealAbs, candRealAbs) {
		return "", false, ErrInvalidMediaPath
	}

	info, err := os.Stat(candRealAbs)
	if err != nil || info.IsDir() {
		return "", false, nil
	}
	return candRealAbs, true, nil
}

func resolveRealPathWithinAnyRoot(candidatePath string, allowedRoots []string) (string, bool) {
	if strings.TrimSpace(candidatePath) == "" || strings.ContainsRune(candidatePath, '\x00') {
		return "", false
	}
	candAbs, err := filepath.Abs(candidatePath)
	if err != nil {
		return "", false
	}
	candReal, err := filepath.EvalSymlinks(candAbs)
	if err != nil {
		return "", false
	}
	candRealAbs, err := filepath.Abs(candReal)
	if err != nil {
		return "", false
	}
	info, err := os.Stat(candRealAbs)
	if err != nil || info.IsDir() {
		return "", false
	}

	for _, root := range allowedRoots {
		if strings.TrimSpace(root) == "" {
			continue
		}
		rootAbs, err := filepath.Abs(root)
		if err != nil {
			continue
		}
		rootReal, err := filepath.EvalSymlinks(rootAbs)
		if err != nil {
			continue
		}
		rootRealAbs, err := filepath.Abs(rootReal)
		if err != nil {
			continue
		}
		if isStrictlyWithin(rootRealAbs, candRealAbs) {
			return candRealAbs, true
		}
	}
	return "", false
}

// FindPublicMediaFileInRoots resolve arquivos para rotas HTTP públicas garantindo confinamento estrito
// nos diretórios raiz permitidos (sem lookup direto arbitrário, sem traversal e sem symlinks externos).
func FindPublicMediaFileInRoots(requestedPath string, allowedRoots []string, extraPaths []string) (string, error) {
	relPath, err := validatePublicRelativePath(requestedPath)
	if err != nil {
		return "", err
	}

	for _, root := range allowedRoots {
		resolved, found, rerr := resolveWithinRoot(root, relPath)
		if rerr != nil {
			return "", rerr
		}
		if found {
			return resolved, nil
		}
	}

	// Busca secundária em extraPaths (Jobs / Clips) para requisições de nome simples,
	// somente quando o arquivo real estiver estritamente contido em uma das raízes permitidas.
	if !strings.Contains(filepath.ToSlash(relPath), "/") {
		baseName := CleanBaseName(relPath)
		cleanTarget := strings.ToLower(baseName)
		cleanStem := strings.TrimSuffix(cleanTarget, filepath.Ext(cleanTarget))
		if cleanTarget != "" {
			for _, p := range extraPaths {
				if strings.TrimSpace(p) == "" {
					continue
				}
				pBase := strings.ToLower(CleanBaseName(p))
				pStem := strings.TrimSuffix(pBase, filepath.Ext(pBase))
				if pBase == cleanTarget || (cleanStem != "" && pStem == cleanStem) {
					if resolved, ok := resolveRealPathWithinAnyRoot(p, allowedRoots); ok {
						return resolved, nil
					}
				}
			}
		}
	}

	return "", ErrMediaNotFound
}

// FindPublicMediaFile resolve arquivos de mídia para rotas HTTP públicas (/media/*, /static/media/*)
// restritos aos diretórios permitidos dentro de dataDir (media, exports, cache e EXTRA_MEDIA_DIRS).
func FindPublicMediaFile(requestedPath string, dataDir string, extraPaths []string) (string, error) {
	return FindPublicMediaFileInRoots(requestedPath, defaultMediaCandidateDirs(dataDir), extraPaths)
}

// FindMediaFile localiza arquivos de vídeo, som ou imagem para uso INTERNO dos workers
// (ingestão local, renderização FFmpeg), aceitando caminhos diretos no host/container.
// Para rotas HTTP públicas, utilize FindPublicMediaFile ou FindPublicMediaFileInRoots.
func FindMediaFile(filename string, dataDir string, extraPaths []string) string {
	if strings.ContainsRune(filename, '\x00') {
		return ""
	}
	decoded, err := url.PathUnescape(filename)
	if err != nil {
		decoded = filename
	}
	if strings.ContainsRune(decoded, '\x00') {
		return ""
	}
	decoded = strings.TrimSpace(decoded)
	normalized := strings.ReplaceAll(decoded, "\\", "/")

	// 1. Caminho direto (uso interno de workers)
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
	candidateDirs := defaultMediaCandidateDirs(dataDir)

	baseName := CleanBaseName(decoded)
	for _, dir := range candidateDirs {
		if relPath, err := validatePublicRelativePath(normalized); err == nil {
			if resolved, found, rerr := resolveWithinRoot(dir, relPath); rerr == nil && found {
				return resolved
			}
		}
		if baseName != "" {
			if baseRel, err := validatePublicRelativePath(baseName); err == nil {
				if resolved, found, rerr := resolveWithinRoot(dir, baseRel); rerr == nil && found {
					return resolved
				}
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
			if pBaseRel, err := validatePublicRelativePath(CleanBaseName(p)); err == nil {
				if resolved, found, rerr := resolveWithinRoot(mediaDir, pBaseRel); rerr == nil && found {
					return resolved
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

		// Capped chunk size para requisições de Range abertas (sem byte final, ex: bytes=123456-).
		// Em vídeos longos de lives (1h+ / 2GB+), entregar o arquivo inteiro até o final satura os 6
		// sockets HTTP/1.1 do navegador Chrome e congela a troca de clipes com "Buscando trecho...".
		// Retornar fatias de 8MB permite streaming suave e cancelamento instantâneo ao trocar de corte.
		const maxChunkSize int64 = 8 * 1024 * 1024 // 8 MB
		if matches[2] == "" && (end-start+1) > maxChunkSize {
			end = start + maxChunkSize - 1
			if end >= fileSize {
				end = fileSize - 1
			}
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

