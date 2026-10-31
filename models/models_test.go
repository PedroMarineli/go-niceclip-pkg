package models

import (
	"encoding/json"
	"testing"
)

func TestClipDataDualJSONUnmarshaling(t *testing.T) {
	// Testa deserialização de payload snake_case (vindo do cache Python v3)
	snakeJSON := `{
		"clip_id": "clip_test_01",
		"job_id": "job_123",
		"live_title": "Gameplay Insana",
		"tier": "S",
		"viral_score": 94.5,
		"start_sec": 10.0,
		"end_sec": 45.0,
		"raw_video_url": "http://localhost:8000/media/test.mp4",
		"metadata": {
			"title": "CLUTCH ÉPICO 🔥",
			"description": "Momento insano",
			"hashtags": ["#shorts"]
		}
	}`

	var clip ClipData
	if err := json.Unmarshal([]byte(snakeJSON), &clip); err != nil {
		t.Fatalf("Falha no unmarshal snake_case: %v", err)
	}
	if clip.ClipID != "clip_test_01" || clip.JobID != "job_123" || clip.DurationSec != 35.0 {
		t.Fatalf("Valores inesperados: %+v", clip)
	}

	// Testa serialização em camelCase (esperado pelo frontend)
	out, err := json.Marshal(clip)
	if err != nil {
		t.Fatalf("Falha no marshal: %v", err)
	}

	var camelMap map[string]interface{}
	_ = json.Unmarshal(out, &camelMap)
	if camelMap["clipId"] != "clip_test_01" {
		t.Fatalf("Esperado clipId em camelCase, obtido: %v", camelMap)
	}
}

