package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"time"
)

// Model turns text into numbers that are close when the meaning is close (llama.cpp with bge-small).
type Model struct{ url string }

// startModel runs llama-server beside us. If it stops, so do we, and Docker starts both again.
func startModel(bin, file string) (*Model, <-chan error, error) {
	cmd := exec.Command(bin, "-m", file, "--embeddings", "--pooling", "cls", "--host", "127.0.0.1", "--port", "8081",
		"-c", "2048", "-b", "512", "-ub", "512", "--parallel", "4", "-t", "2", "--log-disable")
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return nil, nil, err
	}
	died := make(chan error, 1)
	go func() { died <- fmt.Errorf("the model stopped: %v", cmd.Wait()) }()
	return &Model{"http://127.0.0.1:8081"}, died, nil
}

func (m *Model) ready(ctx context.Context) bool {
	req, _ := http.NewRequestWithContext(ctx, "GET", m.url+"/health", nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	res.Body.Close()
	return res.StatusCode == http.StatusOK
}

func (m *Model) embed(ctx context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, 0, len(texts))
	for len(texts) > 0 {
		n := min(32, len(texts))
		vs, err := m.batch(ctx, texts[:n])
		if err != nil {
			return nil, err
		}
		out, texts = append(out, vs...), texts[n:]
	}
	return out, nil
}

func (m *Model) batch(ctx context.Context, texts []string) ([][]float32, error) {
	ctx, stop := context.WithTimeout(ctx, 30*time.Second)
	defer stop()
	body, _ := json.Marshal(map[string]any{"input": texts})
	req, err := http.NewRequestWithContext(ctx, "POST", m.url+"/v1/embeddings", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 200))
		return nil, fmt.Errorf("the model answered %d: %s", res.StatusCode, msg)
	}
	var got struct {
		Data []struct {
			Index     int       `json:"index"`
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
	}
	if err := json.NewDecoder(res.Body).Decode(&got); err != nil {
		return nil, err
	}
	out := make([][]float32, len(texts))
	for _, d := range got.Data {
		if d.Index >= 0 && d.Index < len(out) {
			out[d.Index] = d.Embedding
		}
	}
	for _, v := range out {
		if len(v) == 0 {
			return nil, fmt.Errorf("the model left out a line")
		}
	}
	return out, nil
}
