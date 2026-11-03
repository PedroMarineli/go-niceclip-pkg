package store

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/pedro/go-niceclip-pkg/models"
	"github.com/pedro/go-niceclip-pkg/pg"
)

func (s *Store) UpdateLive(jobID string, newTitle, newURL string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	updated := false
	newTitle = strings.TrimSpace(newTitle)

	if job, ok := s.Jobs[jobID]; ok {
		if newTitle != "" {
			job.VideoTitle = newTitle
		}
		if newURL != "" {
			job.VideoURL = newURL
		}
		job.UpdatedAt = float64(time.Now().Unix())
		for i := range job.Clips {
			if newTitle != "" {
				job.Clips[i].LiveTitle = newTitle
			}
		}
		s.upsertJobPostgresLocked(*job)
		updated = true
	}

	for _, entry := range s.Clips {
		cJob := entry.JobID
		if cJob == "" {
			cJob = entry.ClipData.JobID
		}
		if cJob == jobID && newTitle != "" {
			entry.ClipData.LiveTitle = newTitle
			s.upsertClipPostgresLocked(*entry)
			updated = true
		}
	}

	return updated
}

func (s *Store) DeleteLive(jobID string) (int, int, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	deletedClips := 0
	deletedFiles := 0
	var candidatePaths []string
	stemsToClean := make(map[string]struct{})

	if job, ok := s.Jobs[jobID]; ok {
		if job.VideoPath != "" {
			candidatePaths = append(candidatePaths, job.VideoPath)
		}
		if job.RawVideoURL != "" {
			rawName := filepath.Base(job.RawVideoURL)
			candidatePaths = append(candidatePaths, filepath.Join(s.MediaDir, rawName))
		}
	}

	for clipID, entry := range s.Clips {
		if entry.JobID == jobID || entry.ClipData.JobID == jobID {
			if entry.SrcVideoPath != "" {
				candidatePaths = append(candidatePaths, entry.SrcVideoPath)
			}
			delete(s.Clips, clipID)
			deletedClips++
		}
	}

	if strings.HasPrefix(jobID, "job_cached_") {
		h := strings.TrimPrefix(jobID, "job_cached_")
		stemsToClean["cached_"+h] = struct{}{}
		stemsToClean[h] = struct{}{}
	} else if strings.HasPrefix(jobID, "job_") {
		stemsToClean[strings.TrimPrefix(jobID, "job_")] = struct{}{}
	}

	for _, p := range candidatePaths {
		base := filepath.Base(p)
		stem := strings.TrimSuffix(base, filepath.Ext(base))
		if stem != "" {
			stemsToClean[stem] = struct{}{}
		}
	}

	// Remove arquivos físicos de vídeo dentro de DataDir
	absData, _ := filepath.Abs(s.DataDir)
	for _, p := range candidatePaths {
		absP, err := filepath.Abs(p)
		if err == nil && strings.HasPrefix(strings.ToLower(absP), strings.ToLower(absData)) {
			if err := os.Remove(absP); err == nil {
				deletedFiles++
			}
		}
	}

	// Remove caches associados no disco
	for stem := range stemsToClean {
		if stem == "" {
			continue
		}
		cands := []string{
			filepath.Join(s.CacheDir, stem+".wav"),
			filepath.Join(s.CacheDir, stem+"_16k.wav"),
			filepath.Join(s.CacheDir, stem+"_audio_transcript.json"),
			filepath.Join(s.CacheDir, stem+"_transcript.json"),
			filepath.Join(s.CacheDir, stem+"_audio_energy.json"),
			filepath.Join(s.CacheDir, stem+"_tracking.json"),
			filepath.Join(s.CacheDir, stem+"_motion.json"),
			filepath.Join(s.MediaDir, stem+".mp4"),
			filepath.Join(s.MediaDir, stem+".mkv"),
			filepath.Join(s.MediaDir, stem+".webm"),
		}
		for _, c := range cands {
			if err := os.Remove(c); err == nil {
				deletedFiles++
			}
		}
	}

	_, existedInJobs := s.Jobs[jobID]
	delete(s.Jobs, jobID)

	_ = s.pgClient.Exec(fmt.Sprintf("DELETE FROM clips WHERE job_id = %s;", pg.QuoteLiteral(jobID)))
	_ = s.pgClient.Exec(fmt.Sprintf("DELETE FROM jobs WHERE job_id = %s;", pg.QuoteLiteral(jobID)))

	if !existedInJobs && deletedClips == 0 {
		return 0, 0, false
	}

	return deletedClips, deletedFiles, true
}

func (s *Store) CreateManualClip(targetJobID string, req models.ClipCreateRequest) models.ClipData {
	s.mu.Lock()
	defer s.mu.Unlock()

	if targetJobID == "" {
		targetJobID = req.JobID
	}
	if targetJobID == "" {
		for k := range s.Jobs {
			targetJobID = k
			break
		}
		if targetJobID == "" {
			targetJobID = "live_default"
		}
	}

	liveTitle := "Live Stream"
	rawVideoURL := ""
	var srcVideoPath string

	if job, ok := s.Jobs[targetJobID]; ok {
		if job.VideoTitle != "" {
			liveTitle = job.VideoTitle
		}
		if job.RawVideoURL != "" {
			rawVideoURL = job.RawVideoURL
		}
		srcVideoPath = job.VideoPath
	} else {
		for _, entry := range s.Clips {
			if entry.JobID == targetJobID {
				if entry.ClipData.LiveTitle != "" {
					liveTitle = entry.ClipData.LiveTitle
				}
				if entry.ClipData.RawVideoURL != "" {
					rawVideoURL = entry.ClipData.RawVideoURL
				}
				srcVideoPath = entry.SrcVideoPath
				break
			}
		}
	}

	prefix := targetJobID
	if len(prefix) > 6 {
		prefix = prefix[:6]
	}
	clipID := fmt.Sprintf("clip_%s_%05d", prefix, time.Now().UnixMilli()%100000)

	startSec := math.Max(0.0, req.StartSec)
	endSec := math.Max(startSec+1.0, req.EndSec)
	durSec := math.Round((endSec-startSec)*100) / 100

	var extracted []models.CaptionWord
	// Extrai direto da coluna JSONB transcript_segments do PostgreSQL (Job)
	if job, ok := s.Jobs[targetJobID]; ok && job.Transcript != nil && len(job.Transcript.Words) > 0 {
		for _, w := range job.Transcript.Words {
			if w.End > startSec+0.05 && w.Start < endSec-0.05 {
				ws := math.Round(math.Max(0.0, w.Start-startSec)*1000) / 1000
				we := math.Round(math.Max(ws+0.08, w.End-startSec)*1000) / 1000
				extracted = append(extracted, models.CaptionWord{
					Text:    w.Text,
					Start:   ws,
					End:     we,
					Speaker: w.Speaker,
				})
			}
		}
	}

	if len(extracted) == 0 {
		extracted = []models.CaptionWord{}
	}

	desc := req.Description
	if desc == "" {
		desc = "Corte manual criado no NiceClip Studio."
	}
	tags := req.Hashtags
	if len(tags) == 0 {
		tags = []string{"#shorts", "#viral", "#gaming"}
	}
	tier := req.Tier
	if tier == "" {
		tier = "S"
	}
	score := 92.0
	if req.ViralScore != nil {
		score = *req.ViralScore
	}

	now := float64(time.Now().Unix())
	newClip := models.ClipData{
		ClipID:      clipID,
		JobID:       targetJobID,
		LiveTitle:   liveTitle,
		CreatedAt:   now,
		Tier:        tier,
		ViralScore:  score,
		StartSec:    startSec,
		EndSec:      endSec,
		DurationSec: durSec,
		RawVideoURL: rawVideoURL,
		Metadata: models.ClipMetadata{
			Title:       req.Title,
			Description: desc,
			Hashtags:    tags,
		},
		Explanation: models.ViralExplanation{
			AcousticEnergyPercent: 75.0,
			VisualMotionPercent:   50.0,
			SpeechTriggers:        []string{},
			ExplanationSummary:    "Corte manual criado pelo editor.",
		},
		Tracking: models.TrackingData{Facecam: nil},
		Captions: extracted,
		Effects:  []models.VisualEffectItem{},
	}

	rec := ClipRecord{
		ClipData:     newClip,
		JobID:        targetJobID,
		SrcVideoPath: srcVideoPath,
	}
	s.Clips[clipID] = &rec
	s.upsertClipPostgresLocked(rec)

	if job, ok := s.Jobs[targetJobID]; ok {
		job.Clips = append([]models.ClipData{newClip}, job.Clips...)
		job.UpdatedAt = now
		s.upsertJobPostgresLocked(*job)
	} else {
		newJob := models.JobEntry{
			JobID:       targetJobID,
			Status:      models.StatusCompleted,
			Progress:    100.0,
			Stage:       "Concluído",
			Message:     "Live com corte manual cadastrado",
			VideoTitle:  liveTitle,
			VideoPath:   srcVideoPath,
			RawVideoURL: rawVideoURL,
			VideoURL:    rawVideoURL,
			Clips:       []models.ClipData{newClip},
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		s.Jobs[targetJobID] = &newJob
		s.upsertJobPostgresLocked(newJob)
	}

	return newClip
}

func (s *Store) UpdateClip(clipID string, req models.ClipUpdateRequest) (*models.ClipData, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	rec, ok := s.Clips[clipID]
	if !ok {
		return nil, false
	}

	c := &rec.ClipData
	if req.Title != nil {
		c.Metadata.Title = *req.Title
	}
	if req.Description != nil {
		c.Metadata.Description = *req.Description
	}
	if req.Hashtags != nil {
		c.Metadata.Hashtags = req.Hashtags
	}
	if req.Tier != nil {
		c.Tier = *req.Tier
	}
	if req.ViralScore != nil {
		c.ViralScore = *req.ViralScore
	}
	if req.StartSec != nil {
		c.StartSec = *req.StartSec
	}
	if req.EndSec != nil {
		c.EndSec = *req.EndSec
		c.DurationSec = math.Round(math.Max(1.0, c.EndSec-c.StartSec)*100) / 100
	}
	if req.Tracking != nil {
		c.Tracking = *req.Tracking
	}
	if req.Captions != nil {
		c.Captions = *req.Captions
	}
	if req.Effects != nil {
		c.Effects = *req.Effects
	}
	if req.AudioOffsetSec != nil {
		c.AudioOffsetSec = *req.AudioOffsetSec
	}

	s.upsertClipPostgresLocked(*rec)

	jobID := c.JobID
	if jobID == "" {
		jobID = rec.JobID
	}
	if job, exists := s.Jobs[jobID]; exists {
		for i := range job.Clips {
			if job.Clips[i].ClipID == clipID {
				job.Clips[i] = *c
				break
			}
		}
		s.upsertJobPostgresLocked(*job)
	}

	copyClip := *c
	return &copyClip, true
}

func (s *Store) UpdateLiveFacecam(jobID string, box models.FacecamBox) int {
	s.mu.Lock()
	defer s.mu.Unlock()

	updatedCount := 0
	boxCopy := box

	if job, ok := s.Jobs[jobID]; ok {
		job.FacecamBox = &boxCopy
		for i := range job.Clips {
			b := boxCopy
			job.Clips[i].Tracking.Facecam = &b
			job.Clips[i].Tracking.FacecamBox = &b
			job.Clips[i].Tracking.HasFacecam = true
			job.Clips[i].Tracking.LayoutType = "split_gameplay_facecam"
		}
		job.UpdatedAt = float64(time.Now().Unix())
		s.upsertJobPostgresLocked(*job)
	}

	for _, rec := range s.Clips {
		cJob := rec.JobID
		if cJob == "" {
			cJob = rec.ClipData.JobID
		}
		if cJob == jobID {
			b := boxCopy
			rec.ClipData.Tracking.Facecam = &b
			rec.ClipData.Tracking.FacecamBox = &b
			rec.ClipData.Tracking.HasFacecam = true
			rec.ClipData.Tracking.LayoutType = "split_gameplay_facecam"
			s.upsertClipPostgresLocked(*rec)
			updatedCount++
		}
	}

	return updatedCount
}

func (s *Store) AppendLiveClips(jobID, liveTitle, videoPath, rawVideoURL string, newClips []models.ClipData, facecam *models.FacecamBox) []models.ClipData {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.reloadFromPostgresLocked()
	job, exists := s.Jobs[jobID]
	now := float64(time.Now().Unix())
	if !exists {
		job = &models.JobEntry{
			JobID:       jobID,
			Status:      models.StatusDownloading,
			Progress:    50.0,
			VideoTitle:  liveTitle,
			VideoPath:   videoPath,
			RawVideoURL: rawVideoURL,
			Clips:       []models.ClipData{},
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		s.Jobs[jobID] = job
	}

	if liveTitle != "" {
		job.VideoTitle = liveTitle
	}
	if videoPath != "" && job.VideoPath == "" {
		job.VideoPath = videoPath
	}
	if rawVideoURL != "" && job.RawVideoURL == "" {
		job.RawVideoURL = rawVideoURL
	}
	if facecam != nil && job.FacecamBox == nil {
		fb := *facecam
		job.FacecamBox = &fb
	}

	existingCount := 0
	for _, rec := range s.Clips {
		if rec != nil && rec.JobID == jobID {
			existingCount++
		}
	}
	prefix := jobID
	if len(prefix) > 8 {
		prefix = prefix[:8]
	}

	for i := range newClips {
		clip := newClips[i]
		clip.ClipID = fmt.Sprintf("clip_%s_%03d", prefix, existingCount+i+1)
		clip.JobID = jobID
		if job.VideoTitle != "" {
			clip.LiveTitle = job.VideoTitle
		}
		job.Clips = append(job.Clips, clip)
		rec := ClipRecord{
			ClipData:     clip,
			JobID:        jobID,
			SrcVideoPath: videoPath,
		}
		s.Clips[clip.ClipID] = &rec
		s.upsertClipPostgresLocked(rec)
	}

	job.UpdatedAt = now
	s.upsertJobPostgresLocked(*job)
	return job.Clips
}

func (s *Store) ConsolidateLiveMasterVideo(jobID, finalVideoPath, finalRawVideoURL string, totalDuration float64) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.reloadFromPostgresLocked()
	now := float64(time.Now().Unix())

	if job, ok := s.Jobs[jobID]; ok {
		job.VideoPath = finalVideoPath
		job.RawVideoURL = finalRawVideoURL
		job.VideoDuration = &totalDuration
		job.Status = models.StatusCompleted
		job.Progress = 100.0
		job.Stage = "Live Consolidada"
		job.Message = fmt.Sprintf("Transmissão unificada em MP4 único (%.0fs) com %d cortes sincronizados!", totalDuration, len(job.Clips))
		job.UpdatedAt = now
		s.upsertJobPostgresLocked(*job)
	}
}

func (s *Store) DeleteClip(clipID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	rec, ok := s.Clips[clipID]
	if !ok {
		return false
	}
	delete(s.Clips, clipID)
	_ = s.pgClient.Exec(fmt.Sprintf("DELETE FROM clips WHERE clip_id = %s;", pg.QuoteLiteral(clipID)))

	jobID := rec.JobID
	if jobID == "" {
		jobID = rec.ClipData.JobID
	}
	if job, exists := s.Jobs[jobID]; exists {
		filtered := make([]models.ClipData, 0, len(job.Clips))
		for _, c := range job.Clips {
			if c.ClipID != clipID {
				filtered = append(filtered, c)
			}
		}
		job.Clips = filtered
		job.UpdatedAt = float64(time.Now().Unix())
		s.upsertJobPostgresLocked(*job)
	}

	return true
}

func (s *Store) ListAssets(baseHost string) ([]models.UserAsset, []models.UserAsset) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	all := make([]models.UserAsset, 0, len(s.Assets))
	for _, a := range s.Assets {
		all = append(all, a)
	}
	sort.Slice(all, func(i, j int) bool {
		return all[i].CreatedAt > all[j].CreatedAt
	})

	images := []models.UserAsset{}
	sounds := []models.UserAsset{}
	for _, a := range all {
		item := a
		if strings.HasPrefix(item.URL, "/") && baseHost != "" {
			item.URL = strings.TrimRight(baseHost, "/") + item.URL
		}
		if item.Type == "image" {
			images = append(images, item)
		} else {
			sounds = append(sounds, item)
		}
	}
	return images, sounds
}

func (s *Store) AddAsset(asset models.UserAsset) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Assets[asset.ID] = asset
	s.upsertAssetPostgresLocked(asset)
}

func (s *Store) DeleteAsset(assetID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	a, ok := s.Assets[assetID]
	if !ok {
		return false
	}
	delete(s.Assets, assetID)
	_ = s.pgClient.Exec(fmt.Sprintf("DELETE FROM assets WHERE id = %s;", pg.QuoteLiteral(assetID)))

	targetDir := s.ImagesDir
	if a.Type == "sound" {
		targetDir = s.SoundsDir
	}
	if a.Filename != "" {
		_ = os.Remove(filepath.Join(targetDir, a.Filename))
	}

	return true
}

func (s *Store) SaveDownloadCacheEntry(cacheKey, filePath string, fileSizeBytes int64, entry map[string]interface{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sql := fmt.Sprintf(`
INSERT INTO downloads_cache (cache_key, file_path, file_size_bytes, entry_json, created_at)
VALUES (%s, %s, %d, %s, %f)
ON CONFLICT (cache_key) DO UPDATE SET
	file_path = EXCLUDED.file_path,
	file_size_bytes = EXCLUDED.file_size_bytes,
	entry_json = EXCLUDED.entry_json;`,
		pg.QuoteLiteral(cacheKey),
		pg.QuoteLiteral(filePath),
		fileSizeBytes,
		pg.QuoteJSONB(entry),
		float64(time.Now().Unix()),
	)
	_ = s.pgClient.Exec(sql)
}

func (s *Store) FindDownloadCacheEntry(cacheKey string) (map[string]interface{}, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rows, err := s.pgClient.Query(fmt.Sprintf("SELECT entry_json FROM downloads_cache WHERE cache_key = %s;", pg.QuoteLiteral(cacheKey)))
	if err != nil || len(rows) == 0 {
		return nil, false
	}
	var m map[string]interface{}
	if err := json.Unmarshal([]byte(rows[0]["entry_json"]), &m); err != nil {
		return nil, false
	}
	return m, true
}

func (s *Store) GetCacheStats() (int, float64, []map[string]interface{}) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	entries := []map[string]interface{}{}
	var totalBytes int64
	if rows, err := s.pgClient.Query("SELECT file_size_bytes, entry_json FROM downloads_cache ORDER BY created_at DESC;"); err == nil {
		for _, r := range rows {
			var m map[string]interface{}
			if json.Unmarshal([]byte(r["entry_json"]), &m) == nil {
				entries = append(entries, m)
			}
			if b, err := strconv.ParseInt(r["file_size_bytes"], 10, 64); err == nil {
				totalBytes += b
			}
		}
	}
	mb := math.Round((float64(totalBytes)/(1024*1024))*100) / 100
	return len(entries), mb, entries
}

func (s *Store) ClearDownloadCache() (int, float64) {
	s.mu.Lock()
	defer s.mu.Unlock()

	clearedCount := 0
	var freedBytes int64

	if rows, err := s.pgClient.Query("SELECT file_path FROM downloads_cache;"); err == nil {
		for _, r := range rows {
			fp := r["file_path"]
			if fp != "" {
				if info, err := os.Stat(fp); err == nil && !info.IsDir() && strings.HasPrefix(filepath.Base(fp), "cached_") {
					freedBytes += info.Size()
					if os.Remove(fp) == nil {
						clearedCount++
					}
				}
			}
		}
	}
	_ = s.pgClient.Exec("DELETE FROM downloads_cache;")

	if mediaFiles, err := os.ReadDir(s.MediaDir); err == nil {
		for _, f := range mediaFiles {
			if !f.IsDir() && strings.HasPrefix(f.Name(), "cached_") {
				full := filepath.Join(s.MediaDir, f.Name())
				if info, err := f.Info(); err == nil {
					freedBytes += info.Size()
				}
				if os.Remove(full) == nil {
					clearedCount++
				}
			}
		}
	}

	if cacheFiles, err := os.ReadDir(s.CacheDir); err == nil {
		for _, f := range cacheFiles {
			if f.IsDir() {
				continue
			}
			full := filepath.Join(s.CacheDir, f.Name())
			if info, err := f.Info(); err == nil {
				freedBytes += info.Size()
			}
			if os.Remove(full) == nil {
				clearedCount++
			}
		}
	}

	freedMB := math.Round((float64(freedBytes)/(1024*1024))*100) / 100
	return clearedCount, freedMB
}
