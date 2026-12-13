package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/zalando/go-keyring"
)

const (
	auto   = "자동 · 용도별"
	noCN   = "자동 · 중국 모델 제외"
	brand  = "개발사별"
	family = "제품군별"
	extra  = "개별 모델 · 과금 확인"
	paid   = "Uncensored · 종량제"
)

var categories = []string{auto, noCN, brand, family, extra, paid}
var claudeModels = []string{"claude", "opus", "sonnet", "haiku"}

var families = strings.Fields("luna terra sol astra gpt-oss haiku sonnet opus hydrogen neon carbon argon gemma " +
	"deepseek-flash deepseek-pro glm-flash glm-pro qwen-flash qwen-coder qwen-plus qwen-max kimi-k2 kimi-code kimi-k3 " +
	"minimax-flash minimax-m3 minimax-m4 ministral mistral-small devstral muse llama nemotron grok")

func category(id string) string {
	switch {
	case strings.Contains(strings.ToLower(id), "uncensored"):
		return paid
	case strings.HasPrefix(id, "auto-") && strings.HasSuffix(id, "-no-cn"):
		return noCN
	case id == "auto" || strings.HasPrefix(id, "auto-"):
		return auto
	case slices.Contains(strings.Fields("openai claude gemini deepseek glm qwen kimi minimax mistral meta nvidia xai"), id):
		return brand
	case slices.Contains(families, id):
		return family
	default:
		return extra
	}
}

func baseURL(s string) (string, error) {
	s = strings.TrimSuffix(strings.TrimRight(strings.TrimSpace(s), "/"), "/v1")
	u, e := url.Parse(s)
	if e != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery ||
		(u.Scheme != "https" && !(u.Scheme == "http" && slices.Contains([]string{"localhost", "127.0.0.1", "::1"}, u.Hostname()))) {
		return "", errors.New("HTTPS 서버 주소를 입력하세요. 아이디, 키, 쿼리는 포함하지 마세요")
	}
	return u.String(), nil
}

func validID(id string) bool {
	if id == "" || len(id) > 240 || strings.HasPrefix(id, "-") {
		return false
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_./:@+", r)) {
			return false
		}
	}
	return true
}

func chatID(id, mode string) bool {
	if !validID(id) || strings.HasPrefix(id, "pool-") {
		return false
	}
	if mode != "" && !slices.Contains([]string{"chat", "completion", "responses", "text_completion"}, mode) {
		return false
	}
	for _, prefix := range []string{"auto-image", "auto-edit", "auto-embed", "uncensored-image", "uncensored-edit", "api-image", "api-edit", "api-video"} {
		if id == prefix || strings.HasPrefix(id, prefix+"-") {
			return false
		}
	}
	if mode != "" || !strings.Contains(id, "@") {
		return true
	}
	// Older proxies sometimes omit the mode even for media deployments.
	if !strings.HasSuffix(id, "-subscription") {
		return false
	}
	for _, word := range []string{"image", "embed", "banana", "chroma@", "hidream@"} {
		if strings.Contains(id, word) {
			return false
		}
	}
	return true
}

func listModels(base, key string) ([]string, map[string]bool, error) {
	b, err := baseURL(base)
	if err != nil {
		return nil, nil, err
	}
	if strings.TrimSpace(key) == "" || strings.ContainsAny(key, "\r\n") {
		return nil, nil, errors.New("키를 확인하세요")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", b+"/v1/models", nil)
	if err != nil {
		return nil, nil, errors.New("주소를 확인하세요")
	}
	req.Header.Set("Authorization", "Bearer "+key)
	c := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r, err := c.Do(req)
	if err != nil {
		return nil, nil, errors.New("모델 목록 연결 실패 · 주소와 네트워크를 확인하세요")
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return nil, nil, fmt.Errorf("모델 조회 실패 (HTTP %d) · 주소와 가상 키를 확인하세요", r.StatusCode)
	}
	var reply struct {
		Data []struct {
			ID, Mode string
			Inputs   []string `json:"input_modalities"`
			Vision   *bool    `json:"supports_vision"`
		}
	}
	if json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(&reply) != nil {
		return nil, nil, errors.New("모델 목록 응답 형식이 올바르지 않습니다")
	}
	ids := []string{}
	vision := map[string]bool{}
	for _, m := range reply.Data {
		if chatID(m.ID, m.Mode) {
			ids = append(ids, m.ID)
			if len(m.Inputs) > 0 {
				vision[m.ID] = slices.Contains(m.Inputs, "image")
			} else if m.Vision != nil {
				vision[m.ID] = *m.Vision
			}
		}
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	if len(ids) == 0 {
		return nil, nil, errors.New("사용 가능한 채팅 모델이 없습니다")
	}
	return ids, vision, nil
}

// Use separate credentials per server. Never reuse one server's key on a new origin.
func service(base string) string { return fmt.Sprintf("litellm-setup-%x", sha256.Sum256([]byte(base))) }
func credential(mode, base string) (string, error) {
	var token string
	var err error
	switch mode {
	case "env":
		token = os.Getenv("LITELLM_KEY")
	case "system":
		token, err = keyring.Get(service(base), "litellm")
	default:
		return "", errors.New("인증 방식을 다시 설정하세요")
	}
	if err != nil || strings.TrimSpace(token) == "" {
		return "", errors.New("저장된 키를 읽지 못했습니다. 설정을 다시 실행하세요")
	}
	return strings.TrimSpace(token), nil
}
func saveKey(base, key string) error {
	if keyring.Set(service(base), "litellm", key) != nil {
		return errors.New("OS 암호 저장소에 키를 저장할 수 없습니다. 잠금을 해제하거나 LITELLM_KEY를 사용하세요")
	}
	return nil
}
