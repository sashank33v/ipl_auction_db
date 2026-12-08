package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestF12CloudCompletionReasons(t *testing.T) {
	for _, tc := range []struct {
		name, reason string
		ok           bool
	}{
		{"gemini", "STOP", true}, {"gemini", "MAX_TOKENS", false},
		{"gemini", "SAFETY", false}, {"gemini", "", false},
		{"groq", "stop", true}, {"groq", "length", false},
		{"groq", "content_filter", false}, {"groq", "", false},
	} {
		t.Run(tc.name+"/"+tc.reason, func(t *testing.T) {
			s := testService()
			cloud := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				if tc.name == "gemini" {
					cfg, ok := body["generationConfig"].(map[string]any)
					if !ok || cfg["maxOutputTokens"] != float64(cloudCompletionTokens) {
						t.Error("wrong Gemini token budget")
					}
					fmt.Fprintf(w, `{"candidates":[{"finishReason":%q,"content":{"parts":[{"text":"Use the live auction timer."}]}}]}`, tc.reason)
				} else {
					if body["max_completion_tokens"] != float64(cloudCompletionTokens) {
						t.Error("wrong Groq token budget")
					}
					fmt.Fprintf(w, `{"choices":[{"finish_reason":%q,"message":{"content":"Use the live auction timer."}}]}`, tc.reason)
				}
			}))
			defer cloud.Close()
			got, err := s.generate(context.Background(), provider{tc.name, "test", "key", cloud.URL}, ask{Question: "auction timer"}, facts{})
			if tc.ok {
				if err != nil || got != "Use the live auction timer." {
					t.Fatalf("got %q, %v", got, err)
				}
			} else if err == nil || got != "" {
				t.Fatalf("incomplete output accepted: %q, %v", got, err)
			}
		})
	}
}

func TestF12TruncatedProviderFallback(t *testing.T) {
	for _, secondOK := range []bool{true, false} {
		t.Run(fmt.Sprint(secondOK), func(t *testing.T) {
			s := testService()
			hits := 0
			cloud := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits++
				if r.URL.Path == "/gemini" {
					io.WriteString(w, `{"candidates":[{"finishReason":"MAX_TOKENS","content":{"parts":[{"text":"Incomplete"}]}}]}`)
					return
				}
				if secondOK {
					io.WriteString(w, `{"choices":[{"finish_reason":"stop","message":{"content":"Use the live auction timer."}}]}`)
				} else {
					io.WriteString(w, `{"choices":[{"finish_reason":"length","message":{"content":"Incomplete"}}]}`)
				}
			}))
			defer cloud.Close()
			s.providers = []provider{{"gemini", "test", "key", cloud.URL + "/gemini"}, {"groq", "test", "key", cloud.URL + "/groq"}}
			code, out, _ := request(s, ask{Question: "Explain auction bidding etiquette", Cloud: true}, "", s.origin)
			want := "local"
			if secondOK {
				want = "groq"
			}
			if code != 200 || out.Source != want || hits != 2 || strings.Contains(out.Answer, "Incomplete") {
				t.Fatalf("%d %+v hits=%d", code, out, hits)
			}
		})
	}
}

func TestF12DirectBidIncrementRule(t *testing.T) {
	s := testService()
	cloud := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("static rule reached provider")
		w.WriteHeader(500)
	}))
	defer cloud.Close()
	s.providers = []provider{{"gemini", "test", "key", cloud.URL}}
	code, out, _ := request(s, ask{Question: "What is the ARENA bid increment?", Cloud: true}, "", s.origin)
	if code != 200 || out.Source != "local" {
		t.Fatalf("%d %+v", code, out)
	}
	for _, want := range []string{"0.05 Cr below 1 Cr", "0.10 Cr from 1 to below 5 Cr", "0.25 Cr at 5 Cr and above", "current accepted bid"} {
		if !strings.Contains(out.Answer, want) {
			t.Fatalf("missing %q in %q", want, out.Answer)
		}
	}
	if directBidIncrementRE.MatchString("Explain how bid increments affect my strategy") {
		t.Fatal("strategy incorrectly classified as exact static rule")
	}
}
