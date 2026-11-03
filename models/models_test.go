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

func TestViralExplanationDualJSONUnmarshaling(t *testing.T) {
	// 1. Testa snake_case com speech_triggers
	snakeJSON := `{
		"acoustic_energy_percent": 88.5,
		"visual_motion_percent": 74.2,
		"speech_triggers": ["clutch", "headshot", "ace"],
		"explanation_summary": "Momento de alta tensão aos 01:23: pico acústico e gameplay intenso."
	}`

	var exp1 ViralExplanation
	if err := json.Unmarshal([]byte(snakeJSON), &exp1); err != nil {
		t.Fatalf("Falha no unmarshal snake_case de ViralExplanation: %v", err)
	}
	if exp1.AcousticEnergyPercent != 88.5 {
		t.Errorf("Esperado AcousticEnergyPercent=88.5, obtido %.1f", exp1.AcousticEnergyPercent)
	}
	if exp1.VisualMotionPercent != 74.2 {
		t.Errorf("Esperado VisualMotionPercent=74.2, obtido %.1f", exp1.VisualMotionPercent)
	}
	if len(exp1.SpeechTriggers) != 3 || exp1.SpeechTriggers[0] != "clutch" {
		t.Errorf("Esperado 3 speechTriggers, obtido: %v", exp1.SpeechTriggers)
	}
	if exp1.ExplanationSummary != "Momento de alta tensão aos 01:23: pico acústico e gameplay intenso." {
		t.Errorf("ExplanationSummary incorreto: %s", exp1.ExplanationSummary)
	}

	// 2. Testa camelCase com speechTriggers
	camelJSON := `{
		"acousticEnergyPercent": 92.0,
		"visualMotionPercent": 60.5,
		"speechTriggers": ["gg"],
		"explanationSummary": "Jogada decisiva aos 00:45."
	}`
	var exp2 ViralExplanation
	if err := json.Unmarshal([]byte(camelJSON), &exp2); err != nil {
		t.Fatalf("Falha no unmarshal camelCase de ViralExplanation: %v", err)
	}
	if exp2.AcousticEnergyPercent != 92.0 || exp2.VisualMotionPercent != 60.5 {
		t.Errorf("Valores numéricos inesperados: %+v", exp2)
	}
	if len(exp2.SpeechTriggers) != 1 || exp2.SpeechTriggers[0] != "gg" {
		t.Errorf("Triggers inesperados: %v", exp2.SpeechTriggers)
	}

	// 3. Testa triggers nulos/vazios garantindo que nunca é retornado nil
	nullJSON := `{
		"acoustic_energy_percent": 50.0,
		"speech_triggers": null
	}`
	var exp3 ViralExplanation
	if err := json.Unmarshal([]byte(nullJSON), &exp3); err != nil {
		t.Fatalf("Falha no unmarshal com speech_triggers null: %v", err)
	}
	if exp3.SpeechTriggers == nil {
		t.Fatalf("SpeechTriggers não pode ser nil, esperado []string{}")
	}

	// 4. Testa serialização garantindo que as chaves camelCase estão presentes
	out, err := json.Marshal(exp1)
	if err != nil {
		t.Fatalf("Falha no marshal: %v", err)
	}
	var outMap map[string]interface{}
	_ = json.Unmarshal(out, &outMap)
	for _, key := range []string{"acousticEnergyPercent", "visualMotionPercent", "speechTriggers", "explanationSummary"} {
		if _, ok := outMap[key]; !ok {
			t.Errorf("Chave %s ausente no JSON serializado: %s", key, string(out))
		}
	}
}

func TestClipDataWithExplanationDualUnmarshaling(t *testing.T) {
	// Testa payload com explanation aninhada em snake_case
	rawJSON := `{
		"clip_id": "clip_exp_01",
		"tier": "S",
		"viral_score": 96.0,
		"start_sec": 12.0,
		"end_sec": 42.0,
		"explanation": {
			"acoustic_energy_percent": 89.0,
			"visual_motion_percent": 75.0,
			"speech_triggers": ["bala", "nice"],
			"explanation_summary": "Pico acústico expressivo (89%) aos 00:25."
		}
	}`

	var clip ClipData
	if err := json.Unmarshal([]byte(rawJSON), &clip); err != nil {
		t.Fatalf("Falha no unmarshal de ClipData com explanation: %v", err)
	}
	if clip.Explanation.AcousticEnergyPercent != 89.0 {
		t.Errorf("Esperado AcousticEnergyPercent=89.0, obtido %.1f", clip.Explanation.AcousticEnergyPercent)
	}
	if clip.Explanation.VisualMotionPercent != 75.0 {
		t.Errorf("Esperado VisualMotionPercent=75.0, obtido %.1f", clip.Explanation.VisualMotionPercent)
	}
	if len(clip.Explanation.SpeechTriggers) != 2 || clip.Explanation.SpeechTriggers[1] != "nice" {
		t.Errorf("SpeechTriggers inesperados: %v", clip.Explanation.SpeechTriggers)
	}
	if clip.Explanation.ExplanationSummary != "Pico acústico expressivo (89%) aos 00:25." {
		t.Errorf("ExplanationSummary inesperado: %s", clip.Explanation.ExplanationSummary)
	}

	// Testa ClipData sem explanation garantindo SpeechTriggers inicializado
	emptyJSON := `{ "clip_id": "clip_exp_02" }`
	var emptyClip ClipData
	if err := json.Unmarshal([]byte(emptyJSON), &emptyClip); err != nil {
		t.Fatalf("Falha no unmarshal de ClipData vazio: %v", err)
	}
	if emptyClip.Explanation.SpeechTriggers == nil {
		t.Fatalf("SpeechTriggers deve ser slice não-nulo mesmo quando explanation é omitida")
	}
}

