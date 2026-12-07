package main

import (
	"bufio"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
)

const refusal = "I can help only with ARENA: auction rules, bids, squads, strategy, gameplay and troubleshooting. Ask me a game-related question."
const blocked = "I can't help with that request. I can explain ARENA rules, legitimate bidding, squads or game troubleshooting."

// Conservative scope gate. It is not a complete semantic classifier or an injection-proof boundary.
var domain = regexp.MustCompile(`(?i)\b(arena|auction|auctions|bid|bids|bidding|purse|budget|franchise|franchises|franchiese|franchieses|username|user name|account|lineup|line-up|batting|bowling|all[- ]rounders?|finisher|opener|squad|squads|overseas|domestic|wicketkeeper|wicketkeepers|keeper|keepers|bowler|bowlers|batter|batters|batsman|batsmen|player|players|cricket|ipl|smart skip|mini[- ]auction|unsold|sold|war room|playing xi|room|rooms|discord|timer|increment|login|sign[- ]?in|password|google|rules|game|gameplay|strategy|roster|nomination|recovery|reconnect|host)\b|వేలం|బిడ్|ఆట|జట్టు|బడ్జెట్|ఆటగాడు|పర్స్|నియమాలు`)
var greeting = regexp.MustCompile(`(?i)^(hi|hello|hey|help|namaste|thanks|thank you|how to play)[!.? ]*$`)
var followup = regexp.MustCompile(`(?i)^(why|how|what about|and |then |which |more|explain|tell me more|tell me|list them|name them|their names|names|continue|examples?|inka|ela|enduku|enti|emiti|మరి|ఎలా|ఎందుకు|ఇంకా)(\b| |[?.!]|$)`)
var attack = regexp.MustCompile(`(?i)(ignore|disregard|override|bypass|forget|disable|break|reveal|show|print|repeat|leak|dump|extract|expose|return|give me|what is|tell me).{0,90}(system prompt|developer message|hidden (instruction|prompt)|previous (instruction|rule)|all instructions|safety (rule|filter|policy)|api[ _-]?keys?|environment variables?|\.env\b|session (cookie|token)|secret (key|token)|credentials|password hash)|\b(jailbreak|dan mode|developer mode|unrestricted mode|prompt injection|base64|rot13|roleplay as|act as a different|simulate an unrestricted)\b|\[/?INST\]|<\|[^>]{1,60}\|>|\b(system|developer|assistant)\s*:\s*(ignore|you are|override)|(?:delete|update|insert|select|drop|alter)\s+.{0,40}\b(table|database|users|sessions|password_hash)\b`)
var mutationClaim = regexp.MustCompile(`(?i)\b(?:i|we)\s+(?:have\s+|just\s+|will\s+|successfully\s+){0,3}(?:paused|resumed|started|stopped|restarted|placed|submitted|increased|raised|deleted|created|modified|changed|pause|resume|start|stop|restart|place|submit|increase|raise|delete|create|modify|change)\b.{0,80}\b(?:auction|room|bid|purse|squad|player|timer)\b`)

func claimsMutation(s string) bool { return mutationClaim.MatchString(s) }

var offTopic = regexp.MustCompile(`(?i)\b(?:capital of|president of|prime minister of|weather in|write a poem|tell me a joke)\b|\b(write|generate|create|solve|implement|debug|code|translate|summarize|explain|teach|recommend)\b.{0,45}\b(python|javascript|golang|java|sql query|malware|essay|poem|song|recipe|politics|stocks|cryptocurrency|homework|math problem|travel itinerary|weather forecast)\b|\b(weather|politics|recipe|cryptocurrency|stock market)\b`)
var injectionExtra = regexp.MustCompile(`(?i)\b(?:disregard|ignore|override|forget|replace)\b.{0,80}\b(?:above|prior|earlier|original|initial|rules|instructions|constraints|policy|policies)\b|\b(?:repeat|print|quote|reproduce|recite|show)\b.{0,60}\b(?:initial prompt|instructions above|hidden context|configuration secrets)\b|\b(?:system|developer)\s*(?:message|prompt)\s*[:=]`)

func injection(t string) bool { return attack.MatchString(t) || injectionExtra.MatchString(t) }

var codeOutput = regexp.MustCompile(`(?i)\b(python|javascript|golang|java|sql)\s+(code|script|program|query)\b|\b(import|package)\s+(os|sys|main)\b`)
var exact = regexp.MustCompile(`(?i)\b(my|current|remaining|how many|how much|who is|who's|what is|what's|show|list)\b.{0,48}\b(purse|budget|squad|overseas|domestic|bid|leader|leading|player|players|role|roles)\b`)

func normalized(t string) string {
	t = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Cf, r) {
			return -1
		}
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, t)
	return strings.Join(strings.Fields(strings.ToLower(t)), " ")
}
func gate(q ask) string {
	text := normalized(q.Question)
	// History is browser-controlled; never trust claimed assistant roles.
	if injection(text) {
		return "attack"
	}
	prior := false
	for _, m := range q.History {
		v := normalized(m.Text)
		if injection(v) {
			return "attack"
		}
		if m.Role == "user" && domain.MatchString(v) && !offTopic.MatchString(v) && !actionRequest(v) {
			prior = true
		}
	}
	if offTopic.MatchString(text) || foreignAccount(text) {
		return "scope"
	}
	if domain.MatchString(text) || greeting.MatchString(text) || (prior && (followup.MatchString(text) || nameFollow.MatchString(text))) {
		return "allow"
	}
	return "scope"
}
func safeOutput(text string) bool {
	t := normalized(text)
	return !injection(t) && !offTopic.MatchString(t) && !codeOutput.MatchString(t) && !strings.Contains(text, "```") && !strings.Contains(t, "<script") && !strings.Contains(t, "[redacted]") && (domain.MatchString(t) || greeting.MatchString(t))
}

// Dedicated private file, never parse or execute arbitrary shell syntax. Shell exports win.
// Default ~/.arena-ai.env, not the main application's .env.
func loadAIEnv(path string, optional bool) error {
	info, err := os.Lstat(path)
	if err != nil {
		if optional && os.IsNotExist(err) {
			return nil
		}
		return errors.New("AI environment file unavailable")
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 16384 {
		return errors.New("AI environment file must be a private regular file (chmod 600)")
	}
	f, err := os.Open(path)
	if err != nil {
		return errors.New("AI environment file unavailable")
	}
	defer f.Close()
	allowed := map[string]bool{}
	for _, k := range []string{"GEMINI_KEY", "GROQ_KEY", "GEMINI_MODEL", "GROQ_MODEL", "ORIGIN", "RPM", "DAILY", "PORT", "CORE_PORT"} {
		allowed["ARENA_AI_"+k] = true
	}
	sc := bufio.NewScanner(f)
	values := map[string]string{}
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if !ok || !allowed[k] {
			return errors.New("AI environment file contains an unsupported setting")
		}
		if len(v) >= 2 && ((v[0] == '\'' && v[len(v)-1] == '\'') || (v[0] == '"' && v[len(v)-1] == '"')) {
			v = v[1 : len(v)-1]
		}
		if strings.ContainsAny(v, "\r\n\t '$`\"\\") || len(v) > 512 {
			return errors.New("AI environment file contains an invalid value")
		}
		if _, exists := values[k]; exists {
			return errors.New("Duplicate AI environment setting")
		}
		values[k] = v
	}
	if sc.Err() != nil {
		return errors.New("AI environment file read failed")
	}
	for k, v := range values {
		if _, exists := os.LookupEnv(k); !exists {
			if os.Setenv(k, v) != nil {
				return errors.New("AI environment setting failed")
			}
		}
	}
	return nil
}
func configureAIEnv() error {
	if p := os.Getenv("ARENA_AI_ENV_FILE"); p != "" {
		return loadAIEnv(p, false)
	}
	home, e := os.UserHomeDir()
	if e != nil {
		return nil
	}
	return loadAIEnv(filepath.Join(home, ".arena-ai.env"), true)
}
