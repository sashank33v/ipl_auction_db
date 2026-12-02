package discord6i

import (
	"errors"
	"net"
	"net/url"
	"os"
	"regexp"
	"strings"
)

var snowflake = regexp.MustCompile(`^[0-9]{17,20}$`)
var uuid = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

type Config struct{ DSN, BotToken, ClientID, ClientSecret, GuildID, Origin, Redirect, Listen, CoreURL, PresenceSecret, ImageOrigin string }

func LoadConfig() (Config, error) {
	c := Config{os.Getenv("DISCORD_DATABASE_URL"), os.Getenv("DISCORD_BOT_TOKEN"), os.Getenv("DISCORD_CLIENT_ID"), os.Getenv("DISCORD_CLIENT_SECRET"), os.Getenv("DISCORD_GUILD_ID"), os.Getenv("DISCORD_PUBLIC_ORIGIN"), os.Getenv("DISCORD_REDIRECT_URI"), os.Getenv("DISCORD_LISTEN"), os.Getenv("DISCORD_CORE_URL"), os.Getenv("DISCORD_PRESENCE_SECRET"), os.Getenv("DISCORD_IMAGE_ORIGIN")}
	if c.Listen == "" {
		c.Listen = "127.0.0.1:8895"
	}
	if c.CoreURL == "" {
		c.CoreURL = "http://127.0.0.1:8888"
	}
	host, _, err := net.SplitHostPort(c.Listen)
	if err != nil || net.ParseIP(host) == nil || !net.ParseIP(host).IsLoopback() {
		return c, errors.New("DISCORD_LISTEN must be loopback")
	}
	if c.DSN == "" || c.BotToken == "" || c.ClientSecret == "" || !snowflake.MatchString(c.ClientID) || !snowflake.MatchString(c.GuildID) {
		return c, errors.New("missing or invalid Discord configuration")
	}
	u, e := url.Parse(c.Origin)
	if e != nil || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || !(u.Scheme == "https" || (u.Scheme == "http" && (u.Hostname() == "localhost" || net.ParseIP(u.Hostname()) != nil && net.ParseIP(u.Hostname()).IsLoopback()))) {
		return c, errors.New("DISCORD_PUBLIC_ORIGIN must be HTTPS or local HTTP, no path")
	}
	if c.Redirect != c.Origin+"/discord/oauth/callback" {
		return c, errors.New("redirect must equal public origin + /discord/oauth/callback")
	}
	core, e := url.Parse(c.CoreURL)
	if e != nil || core.User != nil || core.Scheme != "http" || net.ParseIP(core.Hostname()) == nil || !net.ParseIP(core.Hostname()).IsLoopback() || core.Path != "" || core.RawQuery != "" || core.Fragment != "" {
		return c, errors.New("core URL must be local HTTP origin")
	}
	if c.PresenceSecret != "" && len(c.PresenceSecret) < 32 {
		return c, errors.New("presence secret too short")
	}
	if c.ImageOrigin != "" {
		v, e := url.Parse(c.ImageOrigin)
		if e != nil || v.Scheme != "https" || v.Host == "" || v.User != nil || v.Path != "" || v.RawQuery != "" || v.Fragment != "" {
			return c, errors.New("image origin must be public HTTPS origin")
		}
	}
	c.Origin = strings.TrimSuffix(c.Origin, "/")
	return c, nil
}
