// Package models define todos os contratos de dados compartilhados entre os microsserviços
// da NiceClip v4.0, garantindo compatibilidade 100% (camelCase e snake_case) com a v3 e o Flutter Studio.
package models

import (
	"encoding/json"
	"math"
	"time"
)

type JobStatus string

const (
	StatusQueued       JobStatus = "QUEUED"
	StatusDownloading  JobStatus = "DOWNLOADING"
	StatusTranscribing JobStatus = "TRANSCRIBING"
	StatusAnalyzing    JobStatus = "ANALYZING"
	StatusScoring      JobStatus = "SCORING"
	StatusCompleted    JobStatus = "COMPLETED"
	StatusFailed       JobStatus = "FAILED"
)

// CaptionWord representa uma palavra individual transcrita com timestamp preciso.
type CaptionWord struct {
	Text    string  `json:"text"`
	Start   float64 `json:"start"`
	End     float64 `json:"end"`
	Speaker string  `json:"speaker,omitempty"`
}

func (w CaptionWord) Duration() float64 {
	if w.End > w.Start {
		return w.End - w.Start
	}
	return 0
}

// CaptionStyleConfig define o estilo visual e animação das legendas karaokê.
type CaptionStyleConfig struct {
	FontFamily    string  `json:"fontFamily"`
	FontSize      int     `json:"fontSize"`
	PrimaryColor  string  `json:"primaryColor"`
	HighlightColor string `json:"highlightColor"`
	StrokeColor   string  `json:"strokeColor"`
	StrokeWidth   int     `json:"strokeWidth"`
	ShadowColor   string  `json:"shadowColor"`
	ShadowBlur    int     `json:"shadowBlur"`
	PositionY     float64 `json:"positionY"`
	WordsPerBlock int     `json:"wordsPerBlock"`
	AllCaps       bool    `json:"allCaps"`
	AnimationType string  `json:"animationType"`
	BoxBackground bool    `json:"boxBackground"`
	BoxColor      string  `json:"boxColor"`
	BoxOpacity    float64 `json:"boxOpacity"`
}

func DefaultCaptionStyle() CaptionStyleConfig {
	return CaptionStyleConfig{
		FontFamily:     "Montserrat",
		FontSize:       72,
		PrimaryColor:   "#FFFFFF",
		HighlightColor: "#FFE600",
		StrokeColor:    "#000000",
		StrokeWidth:    8,
		ShadowColor:    "rgba(0,0,0,0.85)",
		ShadowBlur:     12,
		PositionY:      72.0,
		WordsPerBlock:  2,
		AllCaps:        true,
		AnimationType:  "pop-in",
		BoxBackground:  false,
		BoxColor:       "#000000",
		BoxOpacity:     0.75,
	}
}

func (c *CaptionStyleConfig) UnmarshalJSON(data []byte) error {
	defaults := DefaultCaptionStyle()
	var raw map[string]interface{}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*c = defaults
	if v, ok := getStr(raw, "fontFamily", "font_family"); ok && v != "" {
		c.FontFamily = v
	}
	if v, ok := getInt(raw, "fontSize", "font_size"); ok && v > 0 {
		c.FontSize = v
	}
	if v, ok := getStr(raw, "primaryColor", "primary_color"); ok && v != "" {
		c.PrimaryColor = v
	}
	if v, ok := getStr(raw, "highlightColor", "highlight_color"); ok && v != "" {
		c.HighlightColor = v
	}
	if v, ok := getStr(raw, "strokeColor", "stroke_color"); ok && v != "" {
		c.StrokeColor = v
	}
	if v, ok := getInt(raw, "strokeWidth", "stroke_width"); ok {
		c.StrokeWidth = v
	}
	if v, ok := getStr(raw, "shadowColor", "shadow_color"); ok && v != "" {
		c.ShadowColor = v
	}
	if v, ok := getInt(raw, "shadowBlur", "shadow_blur"); ok {
		c.ShadowBlur = v
	}
	if v, ok := getFloat(raw, "positionY", "position_y"); ok && v > 0 {
		c.PositionY = v
	}
	if v, ok := getInt(raw, "wordsPerBlock", "words_per_block"); ok && v > 0 {
		c.WordsPerBlock = v
	}
	if v, ok := getBool(raw, "allCaps", "all_caps"); ok {
		c.AllCaps = v
	}
	if v, ok := getStr(raw, "animationType", "animation_type"); ok && v != "" {
		c.AnimationType = v
	}
	if v, ok := getBool(raw, "boxBackground", "box_background"); ok {
		c.BoxBackground = v
	}
	if v, ok := getStr(raw, "boxColor", "box_color"); ok && v != "" {
		c.BoxColor = v
	}
	if v, ok := getFloat(raw, "boxOpacity", "box_opacity"); ok {
		c.BoxOpacity = v
	}
	return nil
}

// FacecamBox representa a bounding box da webcam no vídeo original 16:9.
type FacecamBox struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

func (f FacecamBox) IntX() int      { return int(math.Round(f.X)) }
func (f FacecamBox) IntY() int      { return int(math.Round(f.Y)) }
func (f FacecamBox) IntWidth() int  { return int(math.Round(f.Width)) }
func (f FacecamBox) IntHeight() int { return int(math.Round(f.Height)) }

// TrackingData armazena informações de rastreamento de câmera.
type TrackingData struct {
	Facecam *FacecamBox `json:"facecam,omitempty"`
}

// ClipMetadata armazena título, descrição, hashtags e justificativa de IA.
type ClipMetadata struct {
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Hashtags    []string `json:"hashtags"`
	Category    string   `json:"category,omitempty"`
	Reasoning   string   `json:"reasoning,omitempty"`
}

// VisualEffectItem define um efeito visual ou sonoro na timeline do clipe.
type VisualEffectItem struct {
	ID              string   `json:"id,omitempty"`
	Type            string   `json:"type"`
	Name            string   `json:"name,omitempty"`
	StartSec        float64  `json:"startSec"`
	EndSec          float64  `json:"endSec"`
	Intensity       *float64 `json:"intensity,omitempty"`
	ImageURL        string   `json:"imageUrl,omitempty"`
	AudioURL        string   `json:"audioUrl,omitempty"`
	Volume          *float64 `json:"volume,omitempty"`
	PositionX       *float64 `json:"positionX,omitempty"`
	PositionY       *float64 `json:"positionY,omitempty"`
	Scale           *float64 `json:"scale,omitempty"`
	Rotation        *float64 `json:"rotation,omitempty"`
	Opacity         *float64 `json:"opacity,omitempty"`
	ColorTint       string   `json:"colorTint,omitempty"`
	FilterPreset    string   `json:"filterPreset,omitempty"`
	ZoomScale       *float64 `json:"zoomScale,omitempty"`
	ZoomTarget      string   `json:"zoomTarget,omitempty"`
	ShakeSpeed      *float64 `json:"shakeSpeed,omitempty"`
	GlitchIntensity *float64 `json:"glitchIntensity,omitempty"`
	Brightness      *float64 `json:"brightness,omitempty"`
	Contrast        *float64 `json:"contrast,omitempty"`
	Saturation      *float64 `json:"saturation,omitempty"`
	TextColor       string   `json:"textColor,omitempty"`
	BgColor         string   `json:"bgColor,omitempty"`
	FontSize        *int     `json:"fontSize,omitempty"`
	TeaserStartSec  *float64 `json:"teaserStartSec,omitempty"`
	TransitionType  string   `json:"transitionType,omitempty"`
	BadgeText       string   `json:"badgeText,omitempty"`
	Animation       string   `json:"animation,omitempty"`
	ZoomSpeed       *float64 `json:"zoomSpeed,omitempty"`
}

func (e *VisualEffectItem) UnmarshalJSON(data []byte) error {
	var raw map[string]interface{}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	e.ID, _ = getStr(raw, "id")
	e.Type, _ = getStr(raw, "type")
	e.Name, _ = getStr(raw, "name")
	e.StartSec, _ = getFloat(raw, "startSec", "start_sec")
	e.EndSec, _ = getFloat(raw, "endSec", "end_sec")
	e.Intensity = getFloatPtr(raw, "intensity")
	e.ImageURL, _ = getStr(raw, "imageUrl", "image_url")
	e.AudioURL, _ = getStr(raw, "audioUrl", "audio_url")
	e.Volume = getFloatPtr(raw, "volume")
	e.PositionX = getFloatPtr(raw, "positionX", "position_x")
	e.PositionY = getFloatPtr(raw, "positionY", "position_y")
	e.Scale = getFloatPtr(raw, "scale")
	e.Rotation = getFloatPtr(raw, "rotation")
	e.Opacity = getFloatPtr(raw, "opacity")
	e.ColorTint, _ = getStr(raw, "colorTint", "color_tint")
	e.FilterPreset, _ = getStr(raw, "filterPreset", "filter_preset")
	e.ZoomScale = getFloatPtr(raw, "zoomScale", "zoom_scale")
	e.ZoomTarget, _ = getStr(raw, "zoomTarget", "zoom_target")
	e.ShakeSpeed = getFloatPtr(raw, "shakeSpeed", "shake_speed")
	e.GlitchIntensity = getFloatPtr(raw, "glitchIntensity", "glitch_intensity")
	e.Brightness = getFloatPtr(raw, "brightness")
	e.Contrast = getFloatPtr(raw, "contrast")
	e.Saturation = getFloatPtr(raw, "saturation")
	e.TextColor, _ = getStr(raw, "textColor", "text_color")
	e.BgColor, _ = getStr(raw, "bgColor", "bg_color")
	e.FontSize = getIntPtr(raw, "fontSize", "font_size")
	e.TeaserStartSec = getFloatPtr(raw, "teaserStartSec", "teaser_start_sec")
	e.TransitionType, _ = getStr(raw, "transitionType", "transition_type")
	e.BadgeText, _ = getStr(raw, "badgeText", "badge_text")
	e.Animation, _ = getStr(raw, "animation")
	e.ZoomSpeed = getFloatPtr(raw, "zoomSpeed", "zoom_speed")
	return nil
}

// ClipData representa o contrato completo de um corte viral.
type ClipData struct {
	ClipID      string             `json:"clipId"`
	JobID       string             `json:"jobId,omitempty"`
	LiveTitle   string             `json:"liveTitle,omitempty"`
	CreatedAt   float64            `json:"createdAt,omitempty"`
	Tier        string             `json:"tier"`
	ViralScore  float64            `json:"viralScore"`
	StartSec    float64            `json:"startSec"`
	EndSec      float64            `json:"endSec"`
	DurationSec float64            `json:"durationSec"`
	RawVideoURL string             `json:"rawVideoUrl"`
	Metadata    ClipMetadata       `json:"metadata"`
	Tracking    TrackingData       `json:"tracking"`
	Captions    []CaptionWord      `json:"captions"`
	Effects     []VisualEffectItem `json:"effects"`
}

func (c *ClipData) UnmarshalJSON(data []byte) error {
	var raw map[string]interface{}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	c.ClipID, _ = getStr(raw, "clipId", "clip_id")
	c.JobID, _ = getStr(raw, "jobId", "job_id")
	c.LiveTitle, _ = getStr(raw, "liveTitle", "live_title")
	c.CreatedAt, _ = getFloat(raw, "createdAt", "created_at")
	c.Tier, _ = getStr(raw, "tier")
	if c.Tier == "" {
		c.Tier = "S"
	}
	c.ViralScore, _ = getFloat(raw, "viralScore", "viral_score")
	c.StartSec, _ = getFloat(raw, "startSec", "start_sec")
	c.EndSec, _ = getFloat(raw, "endSec", "end_sec")
	c.DurationSec, _ = getFloat(raw, "durationSec", "duration_sec")
	if c.DurationSec <= 0 && c.EndSec > c.StartSec {
		c.DurationSec = math.Round((c.EndSec-c.StartSec)*100) / 100
	}
	c.RawVideoURL, _ = getStr(raw, "rawVideoUrl", "raw_video_url")

	if mRaw, ok := raw["metadata"]; ok {
		b, _ := json.Marshal(mRaw)
		_ = json.Unmarshal(b, &c.Metadata)
	}
	if c.Metadata.Hashtags == nil {
		c.Metadata.Hashtags = []string{"#shorts", "#gaming", "#viral"}
	}
	if tRaw, ok := raw["tracking"]; ok {
		b, _ := json.Marshal(tRaw)
		_ = json.Unmarshal(b, &c.Tracking)
	}
	if capRaw, ok := raw["captions"]; ok {
		b, _ := json.Marshal(capRaw)
		_ = json.Unmarshal(b, &c.Captions)
	}
	if c.Captions == nil {
		c.Captions = []CaptionWord{}
	}
	if effRaw, ok := raw["effects"]; ok {
		b, _ := json.Marshal(effRaw)
		_ = json.Unmarshal(b, &c.Effects)
	}
	if c.Effects == nil {
		c.Effects = []VisualEffectItem{}
	}
	return nil
}

// JobProcessRequest representa o payload de entrada de POST /api/jobs/process.
type JobProcessRequest struct {
	VideoURL            string   `json:"video_url,omitempty"`
	FilePath            string   `json:"file_path,omitempty"`
	WhisperModel        string   `json:"whisper_model,omitempty"`
	MinClipDuration     *float64 `json:"min_clip_duration,omitempty"`
	MaxClipDuration     *float64 `json:"max_clip_duration,omitempty"`
	MaxClips            int      `json:"max_clips,omitempty"`
	DetectFacecam       *bool    `json:"detect_facecam,omitempty"`
	GenerateCopywriting bool     `json:"generate_copywriting"`
	AlignWords          bool     `json:"align_words"`
	Mode                string   `json:"mode,omitempty"`
}

func (r *JobProcessRequest) UnmarshalJSON(data []byte) error {
	var raw map[string]interface{}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	r.VideoURL, _ = getStr(raw, "video_url", "videoUrl")
	r.FilePath, _ = getStr(raw, "file_path", "filePath")
	r.WhisperModel, _ = getStr(raw, "whisper_model", "whisperModel")
	r.MinClipDuration = getFloatPtr(raw, "min_clip_duration", "minClipDuration")
	r.MaxClipDuration = getFloatPtr(raw, "max_clip_duration", "maxClipDuration")
	if mc, ok := getInt(raw, "max_clips", "maxClips"); ok && mc > 0 {
		r.MaxClips = mc
	} else {
		r.MaxClips = 10
	}
	if df, ok := getBool(raw, "detect_facecam", "detectFacecam"); ok {
		r.DetectFacecam = &df
	}
	if gc, ok := getBool(raw, "generate_copywriting", "generateCopywriting"); ok {
		r.GenerateCopywriting = gc
	} else {
		r.GenerateCopywriting = true
	}
	if aw, ok := getBool(raw, "align_words", "alignWords"); ok {
		r.AlignWords = aw
	} else {
		r.AlignWords = true
	}
	r.Mode, _ = getStr(raw, "mode")
	if r.Mode == "" {
		r.Mode = "clips"
	}
	return nil
}

// JobProgressEvent representa uma atualização em tempo real enviada via WebSocket / Redis PubSub.
type JobProgressEvent struct {
	JobID     string    `json:"job_id"`
	Status    JobStatus `json:"status"`
	Progress  float64   `json:"progress"`
	Stage     string    `json:"stage"`
	Message   string    `json:"message"`
	Timestamp float64   `json:"timestamp"`
}

func NewProgressEvent(jobID string, status JobStatus, progress float64, stage, message string) JobProgressEvent {
	return JobProgressEvent{
		JobID:     jobID,
		Status:    status,
		Progress:  progress,
		Stage:     stage,
		Message:   message,
		Timestamp: float64(time.Now().UnixMilli()) / 1000.0,
	}
}

// JobEntry representa o registro completo de um Job persistido no banco PostgreSQL.
type JobEntry struct {
	JobID         string             `json:"job_id"`
	Status        JobStatus          `json:"status"`
	Progress      float64            `json:"progress"`
	Stage         string             `json:"stage"`
	Message       string             `json:"message"`
	VideoTitle    string             `json:"video_title,omitempty"`
	VideoDuration *float64           `json:"video_duration,omitempty"`
	VideoPath     string             `json:"video_path,omitempty"`
	RawVideoURL   string             `json:"raw_video_url,omitempty"`
	VideoURL      string             `json:"video_url,omitempty"`
	VideoHash     string             `json:"video_hash,omitempty"`
	WavPath       string             `json:"wav_path,omitempty"`
	Clips         []ClipData         `json:"clips"`
	Error         *string            `json:"error"`
	CreatedAt     float64            `json:"created_at"`
	UpdatedAt     float64            `json:"updated_at"`
	Transcript    *TranscriptPayload `json:"transcript_segments,omitempty"`
	AudioEnergy   *AudioEnergyMap    `json:"audio_energy_map,omitempty"`
	VisualMotion  *VisualMotionMap   `json:"visual_motion_map,omitempty"`
	FacecamBox    *FacecamBox        `json:"facecam_box,omitempty"`
	RequestConfig *JobProcessRequest `json:"request_config,omitempty"`
}

// LiveGroup representa uma Live agrupada com seus cortes para GET /api/lives.
type LiveGroup struct {
	JobID         string     `json:"job_id"`
	VideoTitle    string     `json:"video_title"`
	VideoURL      string     `json:"video_url,omitempty"`
	RawVideoURL   string     `json:"raw_video_url,omitempty"`
	CreatedAt     float64    `json:"created_at"`
	VideoDuration *float64   `json:"video_duration,omitempty"`
	ClipsCount    int        `json:"clips_count"`
	Clips         []ClipData `json:"clips"`
}

// LiveUpdateRequest representa o payload de PATCH /api/lives/{job_id}.
type LiveUpdateRequest struct {
	VideoTitle string `json:"videoTitle"`
	VideoURL   string `json:"videoUrl"`
}

func (r *LiveUpdateRequest) UnmarshalJSON(data []byte) error {
	var raw map[string]interface{}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	r.VideoTitle, _ = getStr(raw, "videoTitle", "video_title")
	r.VideoURL, _ = getStr(raw, "videoUrl", "video_url")
	return nil
}

// ClipCreateRequest representa o payload de criação manual de corte.
type ClipCreateRequest struct {
	JobID       string   `json:"jobId,omitempty"`
	Title       string   `json:"title"`
	Description string   `json:"description,omitempty"`
	Hashtags    []string `json:"hashtags,omitempty"`
	StartSec    float64  `json:"startSec"`
	EndSec      float64  `json:"endSec"`
	Tier        string   `json:"tier,omitempty"`
	ViralScore  *float64 `json:"viralScore,omitempty"`
}

func (r *ClipCreateRequest) UnmarshalJSON(data []byte) error {
	var raw map[string]interface{}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	r.JobID, _ = getStr(raw, "jobId", "job_id")
	r.Title, _ = getStr(raw, "title")
	r.Description, _ = getStr(raw, "description")
	r.StartSec, _ = getFloat(raw, "startSec", "start_sec")
	r.EndSec, _ = getFloat(raw, "endSec", "end_sec")
	r.Tier, _ = getStr(raw, "tier")
	r.ViralScore = getFloatPtr(raw, "viralScore", "viral_score")
	if hRaw, ok := raw["hashtags"]; ok {
		b, _ := json.Marshal(hRaw)
		_ = json.Unmarshal(b, &r.Hashtags)
	}
	return nil
}

// ClipUpdateRequest representa o payload de PATCH /api/clips/{clip_id}.
type ClipUpdateRequest struct {
	Title       *string            `json:"title,omitempty"`
	Description *string            `json:"description,omitempty"`
	Hashtags    []string           `json:"hashtags,omitempty"`
	Tier        *string            `json:"tier,omitempty"`
	ViralScore  *float64           `json:"viralScore,omitempty"`
	StartSec    *float64           `json:"startSec,omitempty"`
	EndSec      *float64           `json:"endSec,omitempty"`
	Captions    *[]CaptionWord     `json:"captions,omitempty"`
	Effects     *[]VisualEffectItem `json:"effects,omitempty"`
}

func (r *ClipUpdateRequest) UnmarshalJSON(data []byte) error {
	var raw map[string]interface{}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if v, ok := getStr(raw, "title"); ok {
		r.Title = &v
	}
	if v, ok := getStr(raw, "description"); ok {
		r.Description = &v
	}
	if hRaw, ok := raw["hashtags"]; ok && hRaw != nil {
		b, _ := json.Marshal(hRaw)
		_ = json.Unmarshal(b, &r.Hashtags)
	}
	if v, ok := getStr(raw, "tier"); ok {
		r.Tier = &v
	}
	r.ViralScore = getFloatPtr(raw, "viralScore", "viral_score")
	r.StartSec = getFloatPtr(raw, "startSec", "start_sec")
	r.EndSec = getFloatPtr(raw, "endSec", "end_sec")
	if capRaw, ok := raw["captions"]; ok && capRaw != nil {
		var caps []CaptionWord
		b, _ := json.Marshal(capRaw)
		if err := json.Unmarshal(b, &caps); err == nil {
			r.Captions = &caps
		}
	}
	if effRaw, ok := raw["effects"]; ok && effRaw != nil {
		var effs []VisualEffectItem
		b, _ := json.Marshal(effRaw)
		if err := json.Unmarshal(b, &effs); err == nil {
			r.Effects = &effs
		}
	}
	return nil
}

// FacecamStyleOptions representa configurações visuais da Facecam no render 9:16.
type FacecamStyleOptions struct {
	Enabled         *bool  `json:"enabled,omitempty"`
	IsCircular      bool   `json:"isCircular"`
	BorderThickness int    `json:"borderThickness"`
	BorderColor     string `json:"borderColor"`
	Shadow          bool   `json:"shadow"`
}

// RenderRequest representa o payload enviado para POST /api/clips/{clip_id}/render.
type RenderRequest struct {
	StartSec       *float64            `json:"startSec,omitempty"`
	EndSec         *float64            `json:"endSec,omitempty"`
	Tracking       *TrackingData       `json:"tracking,omitempty"`
	FacecamStyle   *FacecamStyleOptions `json:"facecamStyle,omitempty"`
	CaptionStyle   *CaptionStyleConfig `json:"captionStyle,omitempty"`
	Captions       []CaptionWord       `json:"captions,omitempty"`
	Effects        []VisualEffectItem  `json:"effects,omitempty"`
	UseBlurBg      *bool               `json:"useBlurBg,omitempty"`
	AudioNormalize *bool               `json:"audioNormalize,omitempty"`
	RenderEngine   string              `json:"renderEngine,omitempty"`
}

func (r *RenderRequest) UnmarshalJSON(data []byte) error {
	var raw map[string]interface{}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	r.StartSec = getFloatPtr(raw, "startSec", "start_sec")
	r.EndSec = getFloatPtr(raw, "endSec", "end_sec")
	if tRaw, ok := raw["tracking"]; ok && tRaw != nil {
		var td TrackingData
		b, _ := json.Marshal(tRaw)
		if err := json.Unmarshal(b, &td); err == nil {
			r.Tracking = &td
		}
	}
	if fsRaw := firstRaw(raw, "facecamStyle", "facecam_style"); fsRaw != nil {
		var fs FacecamStyleOptions
		b, _ := json.Marshal(fsRaw)
		if err := json.Unmarshal(b, &fs); err == nil {
			r.FacecamStyle = &fs
		}
	}
	if csRaw := firstRaw(raw, "captionStyle", "caption_style"); csRaw != nil {
		var cs CaptionStyleConfig
		b, _ := json.Marshal(csRaw)
		if err := json.Unmarshal(b, &cs); err == nil {
			r.CaptionStyle = &cs
		}
	}
	if capRaw, ok := raw["captions"]; ok && capRaw != nil {
		b, _ := json.Marshal(capRaw)
		_ = json.Unmarshal(b, &r.Captions)
	}
	if effRaw, ok := raw["effects"]; ok && effRaw != nil {
		b, _ := json.Marshal(effRaw)
		_ = json.Unmarshal(b, &r.Effects)
	}
	if ub, ok := getBool(raw, "useBlurBg", "use_blur_bg"); ok {
		r.UseBlurBg = &ub
	}
	if an, ok := getBool(raw, "audioNormalize", "audio_normalize"); ok {
		r.AudioNormalize = &an
	}
	r.RenderEngine, _ = getStr(raw, "renderEngine", "render_engine")
	return nil
}

// UserAsset representa uma imagem ou efeito sonoro da biblioteca do usuário.
type UserAsset struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Type          string   `json:"type"`
	Filename      string   `json:"filename"`
	URL           string   `json:"url"`
	FileSizeBytes int64    `json:"fileSizeBytes"`
	FileSizeMB    float64  `json:"fileSizeMb"`
	DurationSec   *float64 `json:"durationSec,omitempty"`
	CreatedAt     float64  `json:"createdAt"`
}

func (a *UserAsset) UnmarshalJSON(data []byte) error {
	var raw map[string]interface{}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	a.ID, _ = getStr(raw, "id")
	a.Name, _ = getStr(raw, "name")
	a.Type, _ = getStr(raw, "type")
	a.Filename, _ = getStr(raw, "filename")
	a.URL, _ = getStr(raw, "url")
	if fsb, ok := getInt(raw, "fileSizeBytes", "file_size_bytes"); ok {
		a.FileSizeBytes = int64(fsb)
	}
	a.FileSizeMB, _ = getFloat(raw, "fileSizeMb", "file_size_mb")
	a.DurationSec = getFloatPtr(raw, "durationSec", "duration_sec")
	a.CreatedAt, _ = getFloat(raw, "createdAt", "created_at")
	return nil
}

// ExportItem representa um vídeo final exportado em data/exports.
type ExportItem struct {
	ID            string   `json:"id"`
	Filename      string   `json:"filename"`
	FileSizeBytes int64    `json:"fileSizeBytes"`
	FileSizeMB    float64  `json:"fileSizeMb"`
	CreatedAt     float64  `json:"createdAt"`
	DurationSec   *float64 `json:"durationSec,omitempty"`
	Resolution    string   `json:"resolution"`
	DownloadURL   string   `json:"downloadUrl"`
	FullPath      string   `json:"fullPath"`
}

// SystemConfig agrupa todas as configurações de LLM, Whisper, Curador e Estúdio.
type LLMConfig struct {
	Provider        string   `json:"provider"`
	OllamaURL       string   `json:"ollama_url"`
	OllamaModel     string   `json:"ollama_model"`
	GeminiAPIKey    *string  `json:"gemini_api_key,omitempty"`
	GroqAPIKey      *string  `json:"groq_api_key,omitempty"`
	OpenAIAPIKey    *string  `json:"openai_api_key,omitempty"`
	Temperature     float64  `json:"temperature"`
	DefaultHashtags []string `json:"default_hashtags"`
}

type WhisperConfig struct {
	DefaultModel     string  `json:"default_model"`
	DevicePreference string  `json:"device_preference"`
	Language         string  `json:"language"`
	VADFilter        bool    `json:"vad_filter"`
	VADThreshold     float64 `json:"vad_threshold"`
	InitialPrompt    string  `json:"initial_prompt"`
	HFToken          *string `json:"hf_token,omitempty"`
}

type CuratorConfig struct {
	MinClipDuration  float64 `json:"min_clip_duration"`
	MaxClipDuration  float64 `json:"max_clip_duration"`
	MaxClips         int     `json:"max_clips"`
	StepS            float64 `json:"step_s"`
	MinClipGapS      float64 `json:"min_clip_gap_s"`
	MaxOverlapRatio  float64 `json:"max_overlap_ratio"`
	ContentMode      string  `json:"content_mode"`
	TierSThreshold   float64 `json:"tier_s_threshold"`
	TierAThreshold   float64 `json:"tier_a_threshold"`
	HookBonusEnabled bool    `json:"hook_bonus_enabled"`
	RMSBonusEnabled  bool    `json:"rms_bonus_enabled"`
}

type StudioDefaultsConfig struct {
	DetectFacecamDefault          bool   `json:"detect_facecam_default"`
	UseBlurBgDefault              bool   `json:"use_blur_bg_default"`
	DefaultCaptionFont            string `json:"default_caption_font"`
	DefaultCaptionColor           string `json:"default_caption_color"`
	DefaultHighlightColor         string `json:"default_highlight_color"`
	DefaultStrokeColor            string `json:"default_stroke_color"`
	DefaultStrokeWidth            int    `json:"default_stroke_width"`
	DefaultFacecamBorderColor     string `json:"default_facecam_border_color"`
	DefaultFacecamBorderThickness int    `json:"default_facecam_border_thickness"`
	DefaultFacecamCircular        bool   `json:"default_facecam_circular"`
	DefaultWordsPerBlock          int    `json:"default_words_per_block"`
	DefaultAnimationType          string `json:"default_animation_type"`
	DefaultCaptionPositionY       int    `json:"default_caption_position_y"`
	AudioNormalizeDefault         bool   `json:"audio_normalize_default"`
	PreferredEncoder              string `json:"preferred_encoder"`
}

type SystemConfig struct {
	LLM                LLMConfig            `json:"llm"`
	Whisper            WhisperConfig        `json:"whisper"`
	Curator            CuratorConfig        `json:"curator"`
	Studio             StudioDefaultsConfig `json:"studio"`
	YoutubeCookiesPath *string              `json:"youtube_cookies_path,omitempty"`
}

func DefaultSystemConfig() SystemConfig {
	return SystemConfig{
		LLM: LLMConfig{
			Provider:        "ollama",
			OllamaURL:       "http://localhost:11434",
			OllamaModel:     "qwen2.5:7b",
			Temperature:     0.3,
			DefaultHashtags: []string{"#gaming", "#clutch", "#streamer", "#twitch", "#shorts"},
		},
		Whisper: WhisperConfig{
			DefaultModel:     "large-v3-turbo",
			DevicePreference: "auto",
			Language:         "pt",
			VADFilter:        true,
			VADThreshold:     0.35,
			InitialPrompt:    "Transcrição em português do Brasil de gameplay, live stream, jogos e termos gamers: clutch, kill, capa, rusha, dropa, GG.",
		},
		Curator: CuratorConfig{
			MinClipDuration:  25.0,
			MaxClipDuration:  58.0,
			MaxClips:         10,
			StepS:            3.0,
			MinClipGapS:      15.0,
			MaxOverlapRatio:  0.15,
			ContentMode:      "gaming_action",
			TierSThreshold:   78.0,
			TierAThreshold:   55.0,
			HookBonusEnabled: true,
			RMSBonusEnabled:  true,
		},
		Studio: StudioDefaultsConfig{
			DetectFacecamDefault:          true,
			UseBlurBgDefault:              true,
			DefaultCaptionFont:            "Montserrat",
			DefaultCaptionColor:           "#FFFFFF",
			DefaultHighlightColor:         "#FFE600",
			DefaultStrokeColor:            "#000000",
			DefaultStrokeWidth:            8,
			DefaultFacecamBorderColor:     "#00E5FF",
			DefaultFacecamBorderThickness: 0,
			DefaultFacecamCircular:        false,
			DefaultWordsPerBlock:          2,
			DefaultAnimationType:          "pop-in",
			DefaultCaptionPositionY:       72,
			AudioNormalizeDefault:         true,
			PreferredEncoder:              "auto",
		},
	}
}

type SystemDiagnosticsResponse struct {
	Status                 string   `json:"status"`
	BackendOnline          bool     `json:"backend_online"`
	GPUAvailable           bool     `json:"gpu_available"`
	GPUDeviceName          *string  `json:"gpu_device_name"`
	CudaVersion            *string  `json:"cuda_version"`
	ComputeDevice          string   `json:"compute_device"`
	FFmpegInstalled        bool     `json:"ffmpeg_installed"`
	FFmpegEncoders         []string `json:"ffmpeg_encoders"`
	RecommendedEncoder     string   `json:"recommended_encoder"`
	FasterWhisperAvailable bool     `json:"faster_whisper_available"`
	ActiveLLMProvider      string   `json:"active_llm_provider"`
	LLMOnline              bool     `json:"llm_online"`
	LLMMessage             *string  `json:"llm_message"`
	MediaDirWritable       bool     `json:"media_dir_writable"`
}

type LLMTestRequest struct {
	Provider    string `json:"provider"`
	OllamaURL   string `json:"ollama_url,omitempty"`
	OllamaModel string `json:"ollama_model,omitempty"`
	APIKey      string `json:"api_key,omitempty"`
}

type LLMTestResponse struct {
	Success     bool     `json:"success"`
	Provider    string   `json:"provider"`
	Message     string   `json:"message"`
	LatencyMs   *float64 `json:"latency_ms,omitempty"`
	ModelsFound []string `json:"models_found,omitempty"`
}

// Funções auxiliares de leitura flexível de JSON (camelCase / snake_case)
func firstRaw(m map[string]interface{}, keys ...string) interface{} {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			return v
		}
	}
	return nil
}

func getStr(m map[string]interface{}, keys ...string) (string, bool) {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			if s, ok := v.(string); ok {
				return s, true
			}
		}
	}
	return "", false
}

func getFloat(m map[string]interface{}, keys ...string) (float64, bool) {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			switch n := v.(type) {
			case float64:
				return n, true
			case int:
				return float64(n), true
			case int64:
				return float64(n), true
			}
		}
	}
	return 0, false
}

func getFloatPtr(m map[string]interface{}, keys ...string) *float64 {
	if f, ok := getFloat(m, keys...); ok {
		return &f
	}
	return nil
}

func getInt(m map[string]interface{}, keys ...string) (int, bool) {
	if f, ok := getFloat(m, keys...); ok {
		return int(math.Round(f)), true
	}
	return 0, false
}

func getIntPtr(m map[string]interface{}, keys ...string) *int {
	if i, ok := getInt(m, keys...); ok {
		return &i
	}
	return nil
}

func getBool(m map[string]interface{}, keys ...string) (bool, bool) {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			if b, ok := v.(bool); ok {
				return b, true
			}
		}
	}
	return false, false
}

