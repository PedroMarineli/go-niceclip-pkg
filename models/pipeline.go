package models

// AudioEnergyPoint representa a energia RMS normalizada (0.0 a 1.0) em uma janela de tempo.
type AudioEnergyPoint struct {
	Time float64 `json:"time"`
	RMS  float64 `json:"rms"`
}

// AudioEnergyMap armazena o mapa acústico RMS completo extraído do WAV 16kHz PCM 16-bit.
type AudioEnergyMap struct {
	WindowSec float64            `json:"window_sec"`
	MaxRMS    float64            `json:"max_rms"`
	MeanRMS   float64            `json:"mean_rms"`
	Points    []AudioEnergyPoint `json:"points"`
}

// VisualMotionPoint representa a intensidade de movimento visual (0.0 a 1.0) em um instante.
type VisualMotionPoint struct {
	Time   float64 `json:"time"`
	Motion float64 `json:"motion"`
}

// VisualMotionMap armazena o mapa de movimento visual calculado via OpenCV.
type VisualMotionMap struct {
	WindowSec  float64             `json:"window_sec"`
	MaxMotion  float64             `json:"max_motion"`
	MeanMotion float64             `json:"mean_motion"`
	Points     []VisualMotionPoint `json:"points"`
}

// TranscriptSegment representa uma frase/segmento contínuo com suas palavras alinhadas.
type TranscriptSegment struct {
	Start   float64       `json:"start"`
	End     float64       `json:"end"`
	Text    string        `json:"text"`
	Speaker string        `json:"speaker,omitempty"`
	Words   []CaptionWord `json:"words,omitempty"`
}

// TranscriptPayload armazena a transcrição neural completa (Faster-Whisper + VAD) no PostgreSQL (JSONB).
type TranscriptPayload struct {
	Language string              `json:"language"`
	Duration float64             `json:"duration"`
	Segments []TranscriptSegment `json:"segments"`
	Words    []CaptionWord       `json:"words"`
}

// RenderJobPayload é a mensagem enviada pelo Gateway na fila Redis niceclip:queue:render.
type RenderJobPayload struct {
	RenderID      string        `json:"render_id"`
	ClipID        string        `json:"clip_id"`
	JobID         string        `json:"job_id"`
	SrcVideoPath  string        `json:"src_video_path"`
	ClipData      ClipData      `json:"clip_data"`
	RenderRequest RenderRequest `json:"render_request"`
}

// RenderResultEvent é publicado pelo go-niceclip-render ao concluir/falhar uma renderização.
type RenderResultEvent struct {
	RenderID       string  `json:"render_id"`
	ClipID         string  `json:"clip_id"`
	JobID          string  `json:"job_id"`
	Success        bool    `json:"success"`
	ExportFilename string  `json:"export_filename,omitempty"`
	ExportURL      string  `json:"export_url,omitempty"`
	FullPath       string  `json:"full_path,omitempty"`
	DurationSec    float64 `json:"duration_sec,omitempty"`
	Error          string  `json:"error,omitempty"`
}

