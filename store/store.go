// Package store implementa a camada de persistência estrita em PostgreSQL (postgres:16-alpine)
// da NiceClip v4.0, com migração automática inicial dos bancos legados da v3 (jobs_db.json,
// clips_db.json, assets_db.json, downloads_cache.json e config.json) e colunas JSONB para os
// artefatos intermediários do pipeline (transcript_segments, audio_energy_map, visual_motion_map, facecam_box).
package store

import (
	"encoding/json"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pedro/go-niceclip-pkg/media"
	"github.com/pedro/go-niceclip-pkg/models"
	"github.com/pedro/go-niceclip-pkg/pg"
)

type ClipRecord struct {
	ClipData     models.ClipData `json:"clip_data"`
	JobID        string          `json:"job_id"`
	SrcVideoPath string          `json:"src_video_path"`
}

type Store struct {
	mu          sync.RWMutex
	pgClient    *pg.Client
	DataDir     string
	MediaDir    string
	CacheDir    string
	ExportsDir  string
	AssetsDir   string
	ImagesDir   string
	SoundsDir   string
	ConfigFile  string
	JobsFile    string
	ClipsFile   string
	AssetsFile  string
	Jobs        map[string]*models.JobEntry
	Clips       map[string]*ClipRecord
	Assets      map[string]models.UserAsset
	Config      models.SystemConfig
}

func ResolveDataDir() string {
	if env := os.Getenv("DATA_DIR"); env != "" {
		return env
	}
	candidates := []string{
		filepath.Join("..", "infra-niceclip-platform", "data"),
		filepath.Join("infra-niceclip-platform", "data"),
		"data",
		filepath.Join("..", "data"),
	}
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && info.IsDir() {
			if abs, err := filepath.Abs(c); err == nil {
				return abs
			}
			return c
		}
	}
	abs, _ := filepath.Abs("data")
	return abs
}

func NewStore(dataDir string) *Store {
	if dataDir == "" {
		dataDir = ResolveDataDir()
	}
	mediaDir := filepath.Join(dataDir, "media")
	cacheDir := filepath.Join(dataDir, "cache")
	exportsDir := filepath.Join(dataDir, "exports")
	assetsDir := filepath.Join(mediaDir, "user_assets")
	imagesDir := filepath.Join(assetsDir, "images")
	soundsDir := filepath.Join(assetsDir, "sounds")

	for _, d := range []string{dataDir, mediaDir, cacheDir, exportsDir, assetsDir, imagesDir, soundsDir, filepath.Join(mediaDir, "overlays")} {
		_ = os.MkdirAll(d, 0755)
	}

	pgClient, err := pg.Connect(os.Getenv("DATABASE_URL"), 20*time.Second)
	if err != nil {
		log.Fatalf("[store] ERRO CRÍTICO (PostgreSQL Estrito): O container postgres precisa estar rodando! Detalhe: %v", err)
	}
	log.Printf("[store] Conectado ao PostgreSQL em %s", pgClient.Addr())

	s := &Store{
		pgClient:   pgClient,
		DataDir:    dataDir,
		MediaDir:   mediaDir,
		CacheDir:   cacheDir,
		ExportsDir: exportsDir,
		AssetsDir:  assetsDir,
		ImagesDir:  imagesDir,
		SoundsDir:  soundsDir,
		ConfigFile: filepath.Join(dataDir, "config.json"),
		JobsFile:   filepath.Join(cacheDir, "jobs_db.json"),
		ClipsFile:  filepath.Join(cacheDir, "clips_db.json"),
		AssetsFile: filepath.Join(cacheDir, "assets_db.json"),
		Jobs:       make(map[string]*models.JobEntry),
		Clips:      make(map[string]*ClipRecord),
		Assets:     make(map[string]models.UserAsset),
		Config:     models.DefaultSystemConfig(),
	}

	if err := s.initPostgresSchema(); err != nil {
		log.Fatalf("[store] Falha ao inicializar schema PostgreSQL: %v", err)
	}
	s.LoadFromDisk()
	return s
}

func (s *Store) IsPostgresConnected() bool {
	if s.pgClient == nil {
		return false
	}
	return s.pgClient.Ping() == nil
}

func (s *Store) initPostgresSchema() error {
	ddl := `
CREATE TABLE IF NOT EXISTS system_config (
	id INT PRIMARY KEY,
	config_json JSONB NOT NULL,
	updated_at DOUBLE PRECISION NOT NULL
);

CREATE TABLE IF NOT EXISTS jobs (
	job_id TEXT PRIMARY KEY,
	status TEXT NOT NULL,
	progress DOUBLE PRECISION NOT NULL DEFAULT 0,
	stage TEXT NOT NULL DEFAULT '',
	message TEXT NOT NULL DEFAULT '',
	video_title TEXT NOT NULL DEFAULT '',
	video_duration DOUBLE PRECISION,
	video_path TEXT NOT NULL DEFAULT '',
	raw_video_url TEXT NOT NULL DEFAULT '',
	video_url TEXT NOT NULL DEFAULT '',
	video_hash TEXT NOT NULL DEFAULT '',
	wav_path TEXT NOT NULL DEFAULT '',
	error TEXT,
	created_at DOUBLE PRECISION NOT NULL,
	updated_at DOUBLE PRECISION NOT NULL,
	clips_json JSONB NOT NULL DEFAULT '[]'::jsonb,
	transcript_segments JSONB,
	audio_energy_map JSONB,
	visual_motion_map JSONB,
	facecam_box JSONB,
	request_config JSONB
);

CREATE TABLE IF NOT EXISTS clips (
	clip_id TEXT PRIMARY KEY,
	job_id TEXT NOT NULL,
	src_video_path TEXT NOT NULL DEFAULT '',
	created_at DOUBLE PRECISION NOT NULL,
	tier TEXT NOT NULL DEFAULT 'S',
	viral_score DOUBLE PRECISION NOT NULL DEFAULT 0,
	clip_data JSONB NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_clips_job_id ON clips(job_id);

CREATE TABLE IF NOT EXISTS assets (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	type TEXT NOT NULL,
	filename TEXT NOT NULL,
	url TEXT NOT NULL,
	file_size_bytes BIGINT NOT NULL DEFAULT 0,
	file_size_mb DOUBLE PRECISION NOT NULL DEFAULT 0,
	duration_sec DOUBLE PRECISION,
	created_at DOUBLE PRECISION NOT NULL,
	asset_json JSONB NOT NULL
);

CREATE TABLE IF NOT EXISTS downloads_cache (
	cache_key TEXT PRIMARY KEY,
	file_path TEXT NOT NULL,
	file_size_bytes BIGINT NOT NULL DEFAULT 0,
	entry_json JSONB NOT NULL,
	created_at DOUBLE PRECISION NOT NULL
);
`
	return s.pgClient.Exec(ddl)
}

// LoadFromDisk sincroniza o estado a partir do PostgreSQL; caso o PostgreSQL esteja vazio
// no primeiro boot, importa automaticamente todos os dados legados da v3 em DataDir.
func (s *Store) LoadFromDisk() {
	s.mu.Lock()
	defer s.mu.Unlock()

	jobsCount := s.countTableLocked("jobs")
	clipsCount := s.countTableLocked("clips")

	if jobsCount == 0 && clipsCount == 0 {
		log.Printf("[store] Tabelas PostgreSQL vazias — iniciando auto-importação dos dados da v3 em %s...", s.DataDir)
		s.importV3FilesToPostgresLocked()
	}

	s.reloadFromPostgresLocked()
	log.Printf("[store] Estado PostgreSQL sincronizado: %d jobs, %d clips, %d assets", len(s.Jobs), len(s.Clips), len(s.Assets))
}

func (s *Store) countTableLocked(table string) int {
	rows, err := s.pgClient.Query(fmt.Sprintf("SELECT COUNT(*) AS cnt FROM %s;", table))
	if err != nil || len(rows) == 0 {
		return 0
	}
	n, _ := strconv.Atoi(rows[0]["cnt"])
	return n
}

func (s *Store) importV3FilesToPostgresLocked() {
	// 1. SystemConfig
	if raw, err := os.ReadFile(s.ConfigFile); err == nil {
		var cfg models.SystemConfig
		if err := json.Unmarshal(raw, &cfg); err == nil {
			s.Config = cfg
		}
	}
	s.upsertConfigPostgresLocked(s.Config)

	// 2. Assets
	if raw, err := os.ReadFile(s.AssetsFile); err == nil {
		var rawMap map[string]models.UserAsset
		if err := json.Unmarshal(raw, &rawMap); err == nil {
			for k, v := range rawMap {
				s.Assets[k] = v
			}
		}
	}
	s.scanUserAssetsLocked(s.ImagesDir, "image")
	s.scanUserAssetsLocked(s.SoundsDir, "sound")
	for _, a := range s.Assets {
		s.upsertAssetPostgresLocked(a)
	}

	// 3. Clips
	if raw, err := os.ReadFile(s.ClipsFile); err == nil {
		var rawClips map[string]ClipRecord
		if err := json.Unmarshal(raw, &rawClips); err == nil {
			for k, v := range rawClips {
				rec := v
				if rec.ClipData.ClipID == "" {
					rec.ClipData.ClipID = k
				}
				if rec.ClipData.RawVideoURL == "" || strings.Contains(rec.ClipData.RawVideoURL, `\`) {
					base := media.CleanBaseName(rec.SrcVideoPath)
					if base == "" || base == "." {
						base = "Timeline 1.mov"
					}
					rec.ClipData.RawVideoURL = fmt.Sprintf("http://localhost:8000/media/%s", base)
				}
				s.Clips[k] = &rec
				s.upsertClipPostgresLocked(rec)
			}
		}
	}

	// 4. Jobs
	if raw, err := os.ReadFile(s.JobsFile); err == nil {
		var rawJobs map[string]models.JobEntry
		if err := json.Unmarshal(raw, &rawJobs); err == nil {
			for k, v := range rawJobs {
				jobCopy := v
				if jobCopy.JobID == "" {
					jobCopy.JobID = k
				}
				videoName := media.CleanBaseName(jobCopy.VideoPath)
				if videoName == "" || videoName == "." {
					if jobCopy.RawVideoURL != "" {
						videoName = media.CleanBaseName(jobCopy.RawVideoURL)
					} else {
						videoName = "Timeline 1.mov"
					}
				}
				if jobCopy.VideoPath == "" {
					jobCopy.VideoPath = filepath.Join(s.MediaDir, videoName)
				}
				if jobCopy.RawVideoURL == "" || strings.Contains(jobCopy.RawVideoURL, `\`) {
					jobCopy.RawVideoURL = fmt.Sprintf("http://localhost:8000/media/%s", videoName)
				}
				for idx := range jobCopy.Clips {
					if jobCopy.Clips[idx].RawVideoURL == "" || strings.Contains(jobCopy.Clips[idx].RawVideoURL, `\`) {
						jobCopy.Clips[idx].RawVideoURL = jobCopy.RawVideoURL
					}
				}
				if jobCopy.Clips == nil {
					jobCopy.Clips = []models.ClipData{}
				}
				// Tenta carregar transcrição/energia existentes em cache do disco para enriquecer o JSONB no Postgres
				stem := strings.TrimSuffix(videoName, filepath.Ext(videoName))
				s.enrichJobArtifactsFromCacheLocked(&jobCopy, stem)

				s.Jobs[k] = &jobCopy
				s.upsertJobPostgresLocked(jobCopy)
			}
		}
	}

	// 5. Downloads Cache
	dlCacheFile := filepath.Join(s.CacheDir, "downloads_cache.json")
	if raw, err := os.ReadFile(dlCacheFile); err == nil {
		var data map[string]map[string]interface{}
		if err := json.Unmarshal(raw, &data); err == nil {
			for key, entry := range data {
				fp, _ := entry["file_path"].(string)
				var sizeBytes int64
				if b, ok := entry["file_size_bytes"].(float64); ok {
					sizeBytes = int64(b)
				}
				sql := fmt.Sprintf(`
INSERT INTO downloads_cache (cache_key, file_path, file_size_bytes, entry_json, created_at)
VALUES (%s, %s, %d, %s, %f)
ON CONFLICT (cache_key) DO UPDATE SET
	file_path = EXCLUDED.file_path,
	file_size_bytes = EXCLUDED.file_size_bytes,
	entry_json = EXCLUDED.entry_json;`,
					pg.QuoteLiteral(key),
					pg.QuoteLiteral(fp),
					sizeBytes,
					pg.QuoteJSONB(entry),
					float64(time.Now().Unix()),
				)
				_ = s.pgClient.Exec(sql)
			}
		}
	}

	log.Printf("[store] Migração v3 -> PostgreSQL concluída: %d jobs, %d clips, %d assets importados!", len(s.Jobs), len(s.Clips), len(s.Assets))
}

func (s *Store) enrichJobArtifactsFromCacheLocked(job *models.JobEntry, stem string) {
	if stem == "" {
		return
	}
	for _, cand := range []string{
		filepath.Join(s.CacheDir, stem+"_audio_transcript.json"),
		filepath.Join(s.CacheDir, stem+"_transcript.json"),
	} {
		if raw, err := os.ReadFile(cand); err == nil {
			var tp models.TranscriptPayload
			if json.Unmarshal(raw, &tp) == nil && (len(tp.Words) > 0 || len(tp.Segments) > 0) {
				job.Transcript = &tp
				break
			}
		}
	}
}

func (s *Store) reloadFromPostgresLocked() {
	// 1. Config
	if rows, err := s.pgClient.Query("SELECT config_json FROM system_config WHERE id = 1;"); err == nil && len(rows) > 0 {
		var cfg models.SystemConfig
		if json.Unmarshal([]byte(rows[0]["config_json"]), &cfg) == nil {
			s.Config = cfg
			s.applyConfigEnvLocked()
		}
	}

	// 2. Assets
	newAssets := make(map[string]models.UserAsset)
	if rows, err := s.pgClient.Query("SELECT id, asset_json FROM assets;"); err == nil {
		for _, r := range rows {
			var a models.UserAsset
			if json.Unmarshal([]byte(r["asset_json"]), &a) == nil {
				newAssets[r["id"]] = a
			}
		}
	}
	s.Assets = newAssets
	// Auto-scan novas imagens/sons adicionados no diretório compartilhado
	s.scanUserAssetsLocked(s.ImagesDir, "image")
	s.scanUserAssetsLocked(s.SoundsDir, "sound")

	// 3. Clips
	newClips := make(map[string]*ClipRecord)
	if rows, err := s.pgClient.Query("SELECT clip_id, job_id, src_video_path, clip_data FROM clips;"); err == nil {
		for _, r := range rows {
			var cd models.ClipData
			if json.Unmarshal([]byte(r["clip_data"]), &cd) == nil {
				if cd.RawVideoURL == "" || strings.Contains(cd.RawVideoURL, `\`) {
					base := media.CleanBaseName(r["src_video_path"])
					if base == "" || base == "." {
						base = "Timeline 1.mov"
					}
					cd.RawVideoURL = fmt.Sprintf("http://localhost:8000/media/%s", base)
				}
				newClips[r["clip_id"]] = &ClipRecord{
					ClipData:     cd,
					JobID:        r["job_id"],
					SrcVideoPath: r["src_video_path"],
				}
			}
		}
	}
	s.Clips = newClips

	// 4. Jobs
	newJobs := make(map[string]*models.JobEntry)
	if rows, err := s.pgClient.Query(`
SELECT job_id, status, progress, stage, message, video_title, video_duration,
       video_path, raw_video_url, video_url, video_hash, wav_path, error,
       created_at, updated_at, clips_json, transcript_segments,
       audio_energy_map, visual_motion_map, facecam_box, request_config
FROM jobs;`); err == nil {
		for _, r := range rows {
			prog, _ := strconv.ParseFloat(r["progress"], 64)
			cAt, _ := strconv.ParseFloat(r["created_at"], 64)
			uAt, _ := strconv.ParseFloat(r["updated_at"], 64)
			var vDur *float64
			if r["video_duration"] != "" {
				if d, err := strconv.ParseFloat(r["video_duration"], 64); err == nil {
					vDur = &d
				}
			}
			var errPtr *string
			if r["error"] != "" {
				eStr := r["error"]
				errPtr = &eStr
			}
			var clips []models.ClipData
			if r["clips_json"] != "" {
				_ = json.Unmarshal([]byte(r["clips_json"]), &clips)
			}
			if clips == nil {
				clips = []models.ClipData{}
			}
			var tp *models.TranscriptPayload
			if r["transcript_segments"] != "" {
				var val models.TranscriptPayload
				if json.Unmarshal([]byte(r["transcript_segments"]), &val) == nil {
					tp = &val
				}
			}
			var ae *models.AudioEnergyMap
			if r["audio_energy_map"] != "" {
				var val models.AudioEnergyMap
				if json.Unmarshal([]byte(r["audio_energy_map"]), &val) == nil {
					ae = &val
				}
			}
			var vm *models.VisualMotionMap
			if r["visual_motion_map"] != "" {
				var val models.VisualMotionMap
				if json.Unmarshal([]byte(r["visual_motion_map"]), &val) == nil {
					vm = &val
				}
			}
			var fb *models.FacecamBox
			if r["facecam_box"] != "" {
				var val models.FacecamBox
				if json.Unmarshal([]byte(r["facecam_box"]), &val) == nil {
					fb = &val
				}
			}
			var rc *models.JobProcessRequest
			if r["request_config"] != "" {
				var val models.JobProcessRequest
				if json.Unmarshal([]byte(r["request_config"]), &val) == nil {
					rc = &val
				}
			}

			j := &models.JobEntry{
				JobID:         r["job_id"],
				Status:        models.JobStatus(r["status"]),
				Progress:      prog,
				Stage:         r["stage"],
				Message:       r["message"],
				VideoTitle:    r["video_title"],
				VideoDuration: vDur,
				VideoPath:     r["video_path"],
				RawVideoURL:   r["raw_video_url"],
				VideoURL:      r["video_url"],
				VideoHash:     r["video_hash"],
				WavPath:       r["wav_path"],
				Clips:         clips,
				Error:         errPtr,
				CreatedAt:     cAt,
				UpdatedAt:     uAt,
				Transcript:    tp,
				AudioEnergy:   ae,
				VisualMotion:  vm,
				FacecamBox:    fb,
				RequestConfig: rc,
			}
			newJobs[j.JobID] = j
		}
	}
	s.Jobs = newJobs
}

func (s *Store) upsertConfigPostgresLocked(cfg models.SystemConfig) {
	sql := fmt.Sprintf(`
INSERT INTO system_config (id, config_json, updated_at)
VALUES (1, %s, %f)
ON CONFLICT (id) DO UPDATE SET
	config_json = EXCLUDED.config_json,
	updated_at = EXCLUDED.updated_at;`,
		pg.QuoteJSONB(cfg),
		float64(time.Now().Unix()),
	)
	if err := s.pgClient.Exec(sql); err != nil {
		log.Printf("[store] Erro ao salvar config no PostgreSQL: %v", err)
	}
}

func (s *Store) upsertAssetPostgresLocked(a models.UserAsset) {
	sql := fmt.Sprintf(`
INSERT INTO assets (id, name, type, filename, url, file_size_bytes, file_size_mb, duration_sec, created_at, asset_json)
VALUES (%s, %s, %s, %s, %s, %d, %f, %s, %f, %s)
ON CONFLICT (id) DO UPDATE SET
	name = EXCLUDED.name,
	url = EXCLUDED.url,
	asset_json = EXCLUDED.asset_json;`,
		pg.QuoteLiteral(a.ID),
		pg.QuoteLiteral(a.Name),
		pg.QuoteLiteral(a.Type),
		pg.QuoteLiteral(a.Filename),
		pg.QuoteLiteral(a.URL),
		a.FileSizeBytes,
		a.FileSizeMB,
		pg.QuoteNullableFloat(a.DurationSec),
		a.CreatedAt,
		pg.QuoteJSONB(a),
	)
	if err := s.pgClient.Exec(sql); err != nil {
		log.Printf("[store] Erro ao salvar asset %s no PostgreSQL: %v", a.ID, err)
	}
}

func (s *Store) upsertClipPostgresLocked(rec ClipRecord) {
	c := rec.ClipData
	jID := rec.JobID
	if jID == "" {
		jID = c.JobID
	}
	cAt := c.CreatedAt
	if cAt <= 0 {
		cAt = float64(time.Now().Unix())
	}
	tier := c.Tier
	if tier == "" {
		tier = "S"
	}
	sql := fmt.Sprintf(`
INSERT INTO clips (clip_id, job_id, src_video_path, created_at, tier, viral_score, clip_data)
VALUES (%s, %s, %s, %f, %s, %f, %s)
ON CONFLICT (clip_id) DO UPDATE SET
	job_id = EXCLUDED.job_id,
	src_video_path = EXCLUDED.src_video_path,
	tier = EXCLUDED.tier,
	viral_score = EXCLUDED.viral_score,
	clip_data = EXCLUDED.clip_data;`,
		pg.QuoteLiteral(c.ClipID),
		pg.QuoteLiteral(jID),
		pg.QuoteLiteral(rec.SrcVideoPath),
		cAt,
		pg.QuoteLiteral(tier),
		c.ViralScore,
		pg.QuoteJSONB(c),
	)
	if err := s.pgClient.Exec(sql); err != nil {
		log.Printf("[store] Erro ao salvar clip %s no PostgreSQL: %v", c.ClipID, err)
	}
}

func (s *Store) upsertJobPostgresLocked(job models.JobEntry) {
	if job.Clips == nil {
		job.Clips = []models.ClipData{}
	}
	cAt := job.CreatedAt
	if cAt <= 0 {
		cAt = float64(time.Now().Unix())
	}
	uAt := job.UpdatedAt
	if uAt <= 0 {
		uAt = cAt
	}
	sql := fmt.Sprintf(`
INSERT INTO jobs (
	job_id, status, progress, stage, message, video_title, video_duration,
	video_path, raw_video_url, video_url, video_hash, wav_path, error,
	created_at, updated_at, clips_json, transcript_segments,
	audio_energy_map, visual_motion_map, facecam_box, request_config
) VALUES (
	%s, %s, %f, %s, %s, %s, %s,
	%s, %s, %s, %s, %s, %s,
	%f, %f, %s, %s,
	%s, %s, %s, %s
) ON CONFLICT (job_id) DO UPDATE SET
	status = EXCLUDED.status,
	progress = EXCLUDED.progress,
	stage = EXCLUDED.stage,
	message = EXCLUDED.message,
	video_title = EXCLUDED.video_title,
	video_duration = COALESCE(EXCLUDED.video_duration, jobs.video_duration),
	video_path = CASE WHEN EXCLUDED.video_path <> '' THEN EXCLUDED.video_path ELSE jobs.video_path END,
	raw_video_url = CASE WHEN EXCLUDED.raw_video_url <> '' THEN EXCLUDED.raw_video_url ELSE jobs.raw_video_url END,
	video_url = CASE WHEN EXCLUDED.video_url <> '' THEN EXCLUDED.video_url ELSE jobs.video_url END,
	video_hash = CASE WHEN EXCLUDED.video_hash <> '' THEN EXCLUDED.video_hash ELSE jobs.video_hash END,
	wav_path = CASE WHEN EXCLUDED.wav_path <> '' THEN EXCLUDED.wav_path ELSE jobs.wav_path END,
	error = EXCLUDED.error,
	updated_at = EXCLUDED.updated_at,
	clips_json = EXCLUDED.clips_json,
	transcript_segments = COALESCE(EXCLUDED.transcript_segments, jobs.transcript_segments),
	audio_energy_map = COALESCE(EXCLUDED.audio_energy_map, jobs.audio_energy_map),
	visual_motion_map = COALESCE(EXCLUDED.visual_motion_map, jobs.visual_motion_map),
	facecam_box = COALESCE(EXCLUDED.facecam_box, jobs.facecam_box),
	request_config = COALESCE(EXCLUDED.request_config, jobs.request_config);`,
		pg.QuoteLiteral(job.JobID),
		pg.QuoteLiteral(string(job.Status)),
		job.Progress,
		pg.QuoteLiteral(job.Stage),
		pg.QuoteLiteral(job.Message),
		pg.QuoteLiteral(job.VideoTitle),
		pg.QuoteNullableFloat(job.VideoDuration),
		pg.QuoteLiteral(job.VideoPath),
		pg.QuoteLiteral(job.RawVideoURL),
		pg.QuoteLiteral(job.VideoURL),
		pg.QuoteLiteral(job.VideoHash),
		pg.QuoteLiteral(job.WavPath),
		pg.QuoteNullableString(job.Error),
		cAt,
		uAt,
		pg.QuoteJSONB(job.Clips),
		pg.QuoteJSONB(job.Transcript),
		pg.QuoteJSONB(job.AudioEnergy),
		pg.QuoteJSONB(job.VisualMotion),
		pg.QuoteJSONB(job.FacecamBox),
		pg.QuoteJSONB(job.RequestConfig),
	)
	if err := s.pgClient.Exec(sql); err != nil {
		log.Printf("[store] Erro ao salvar job %s no PostgreSQL: %v", job.JobID, err)
	}
}

func (s *Store) scanUserAssetsLocked(dirPath, assetType string) {
	entries, err := os.ReadDir(dirPath)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		fname := entry.Name()
		exists := false
		for _, a := range s.Assets {
			if a.Filename == fname {
				exists = true
				break
			}
		}
		if exists {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		fullPath := filepath.Join(dirPath, fname)
		id := fmt.Sprintf("asset_%x", time.Now().UnixNano()%0xffffffff)
		stem := strings.TrimSuffix(fname, filepath.Ext(fname))
		name := strings.Title(strings.ReplaceAll(strings.ReplaceAll(stem, "_", " "), "-", " "))
		subFolder := "images"
		var dur *float64
		if assetType == "sound" {
			subFolder = "sounds"
			dur = media.GetMediaDuration(fullPath)
		}
		sizeBytes := info.Size()
		sizeMB := math.Round((float64(sizeBytes)/(1024*1024))*100) / 100
		asset := models.UserAsset{
			ID:            id,
			Name:          name,
			Type:          assetType,
			Filename:      fname,
			URL:           fmt.Sprintf("/media/user_assets/%s/%s", subFolder, fname),
			FileSizeBytes: sizeBytes,
			FileSizeMB:    sizeMB,
			DurationSec:   dur,
			CreatedAt:     float64(info.ModTime().Unix()),
		}
		s.Assets[id] = asset
		s.upsertAssetPostgresLocked(asset)
	}
}

func (s *Store) SaveConfig(cfg models.SystemConfig) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Config = cfg
	s.applyConfigEnvLocked()
	s.upsertConfigPostgresLocked(cfg)
	return nil
}

func (s *Store) GetConfig() models.SystemConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.Config
}

func (s *Store) applyConfigEnvLocked() {
	if s.Config.LLM.Provider != "" {
		_ = os.Setenv("LLM_PROVIDER", s.Config.LLM.Provider)
	}
	if s.Config.LLM.GeminiAPIKey != nil && *s.Config.LLM.GeminiAPIKey != "" {
		_ = os.Setenv("GEMINI_API_KEY", *s.Config.LLM.GeminiAPIKey)
	}
	if s.Config.LLM.GroqAPIKey != nil && *s.Config.LLM.GroqAPIKey != "" {
		_ = os.Setenv("GROQ_API_KEY", *s.Config.LLM.GroqAPIKey)
	}
	if s.Config.LLM.OpenAIAPIKey != nil && *s.Config.LLM.OpenAIAPIKey != "" {
		_ = os.Setenv("OPENAI_API_KEY", *s.Config.LLM.OpenAIAPIKey)
	}
	if s.Config.LLM.OllamaURL != "" {
		_ = os.Setenv("OLLAMA_BASE_URL", s.Config.LLM.OllamaURL)
	}
	if s.Config.LLM.OllamaModel != "" {
		_ = os.Setenv("OLLAMA_MODEL", s.Config.LLM.OllamaModel)
	}
	if s.Config.Whisper.HFToken != nil && *s.Config.Whisper.HFToken != "" {
		_ = os.Setenv("HF_TOKEN", *s.Config.Whisper.HFToken)
	}
	if s.Config.YoutubeCookiesPath != nil && *s.Config.YoutubeCookiesPath != "" {
		_ = os.Setenv("YTDLP_COOKIES", *s.Config.YoutubeCookiesPath)
	}
}

// Métodos de consulta e mutação para Jobs, Lives e Clips

func (s *Store) ExtraMediaPaths() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	paths := make([]string, 0, len(s.Jobs)+len(s.Clips))
	for _, j := range s.Jobs {
		if j.VideoPath != "" {
			paths = append(paths, j.VideoPath)
		}
	}
	for _, c := range s.Clips {
		if c.SrcVideoPath != "" {
			paths = append(paths, c.SrcVideoPath)
		}
	}
	return paths
}

func (s *Store) ListJobs() []models.JobEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	res := make([]models.JobEntry, 0, len(s.Jobs))
	for _, j := range s.Jobs {
		res = append(res, *j)
	}
	sort.Slice(res, func(i, j int) bool {
		return res[i].CreatedAt > res[j].CreatedAt
	})
	return res
}

func (s *Store) GetJob(jobID string) (*models.JobEntry, bool) {
	s.mu.RLock()
	j, ok := s.Jobs[jobID]
	s.mu.RUnlock()
	if ok {
		copyJob := *j
		return &copyJob, true
	}
	// Caso outro microsserviço tenha inserido/atualizado diretamente no PostgreSQL, recarrega
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reloadFromPostgresLocked()
	if j2, ok2 := s.Jobs[jobID]; ok2 {
		copyJob := *j2
		return &copyJob, true
	}
	return nil, false
}

func (s *Store) UpsertJob(job models.JobEntry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Jobs[job.JobID] = &job
	s.upsertJobPostgresLocked(job)
	for _, clip := range job.Clips {
		rec := ClipRecord{
			ClipData:     clip,
			JobID:        job.JobID,
			SrcVideoPath: job.VideoPath,
		}
		s.Clips[clip.ClipID] = &rec
		s.upsertClipPostgresLocked(rec)
	}
}

func (s *Store) UpdateJobProgress(ev models.JobProgressEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if j, ok := s.Jobs[ev.JobID]; ok {
		j.Status = ev.Status
		j.Progress = ev.Progress
		j.Stage = ev.Stage
		j.Message = ev.Message
		j.UpdatedAt = ev.Timestamp
	}
	sql := fmt.Sprintf(`
UPDATE jobs
SET status = %s, progress = %f, stage = %s, message = %s, updated_at = %f
WHERE job_id = %s;`,
		pg.QuoteLiteral(string(ev.Status)),
		ev.Progress,
		pg.QuoteLiteral(ev.Stage),
		pg.QuoteLiteral(ev.Message),
		ev.Timestamp,
		pg.QuoteLiteral(ev.JobID),
	)
	_ = s.pgClient.Exec(sql)
}

func (s *Store) ListAllClips() []models.ClipData {
	s.mu.RLock()
	defer s.mu.RUnlock()
	res := make([]models.ClipData, 0, len(s.Clips))
	for _, entry := range s.Clips {
		c := entry.ClipData
		if c.RawVideoURL == "" || strings.Contains(c.RawVideoURL, `\`) {
			fname := media.CleanBaseName(entry.SrcVideoPath)
			if fname == "" || fname == "." {
				fname = "Timeline 1.mov"
			}
			c.RawVideoURL = fmt.Sprintf("http://localhost:8000/media/%s", fname)
		}
		res = append(res, c)
	}
	sort.Slice(res, func(i, j int) bool {
		return res[i].CreatedAt > res[j].CreatedAt
	})
	return res
}

func (s *Store) GetClip(clipID string) (*ClipRecord, bool) {
	s.mu.RLock()
	rec, ok := s.Clips[clipID]
	s.mu.RUnlock()
	if ok {
		copyRec := *rec
		return &copyRec, true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reloadFromPostgresLocked()
	if rec2, ok2 := s.Clips[clipID]; ok2 {
		copyRec := *rec2
		return &copyRec, true
	}
	return nil, false
}

func (s *Store) ListLives() []models.LiveGroup {
	s.mu.RLock()
	defer s.mu.RUnlock()

	livesMap := make(map[string]*models.LiveGroup)

	for jobID, job := range s.Jobs {
		rawURL := job.RawVideoURL
		if (rawURL == "" || strings.Contains(rawURL, `\`)) && job.VideoPath != "" {
			rawURL = fmt.Sprintf("http://localhost:8000/media/%s", media.CleanBaseName(job.VideoPath))
		}
		title := job.VideoTitle
		if title == "" {
			suffix := jobID
			if len(suffix) > 6 {
				suffix = suffix[len(suffix)-6:]
			}
			title = fmt.Sprintf("Live Stream #%s", suffix)
		}
		clips := make([]models.ClipData, len(job.Clips))
		copy(clips, job.Clips)
		for idx := range clips {
			if clips[idx].RawVideoURL == "" || strings.Contains(clips[idx].RawVideoURL, `\`) {
				clips[idx].RawVideoURL = rawURL
			}
		}
		createdAt := job.CreatedAt
		if createdAt <= 0 {
			createdAt = job.UpdatedAt
		}
		livesMap[jobID] = &models.LiveGroup{
			JobID:         jobID,
			VideoTitle:    title,
			VideoURL:      job.VideoURL,
			RawVideoURL:   rawURL,
			CreatedAt:     createdAt,
			VideoDuration: job.VideoDuration,
			ClipsCount:    len(clips),
			Clips:         clips,
		}
	}

	for _, entry := range s.Clips {
		c := entry.ClipData
		jID := c.JobID
		if jID == "" {
			jID = entry.JobID
		}
		if jID == "" {
			jID = "live_default"
		}
		grp, exists := livesMap[jID]
		if !exists {
			title := c.LiveTitle
			if title == "" {
				title = fmt.Sprintf("Live Stream #%s", jID)
			}
			grp = &models.LiveGroup{
				JobID:       jID,
				VideoTitle:  title,
				RawVideoURL: c.RawVideoURL,
				CreatedAt:   c.CreatedAt,
				Clips:       []models.ClipData{},
			}
			livesMap[jID] = grp
		}
		alreadyIn := false
		for _, existing := range grp.Clips {
			if existing.ClipID == c.ClipID {
				alreadyIn = true
				break
			}
		}
		if !alreadyIn {
			grp.Clips = append(grp.Clips, c)
			grp.ClipsCount = len(grp.Clips)
		}
	}

	res := make([]models.LiveGroup, 0, len(livesMap))
	for _, g := range livesMap {
		res = append(res, *g)
	}
	sort.Slice(res, func(i, j int) bool {
		return res[i].CreatedAt > res[j].CreatedAt
	})
	return res
}
