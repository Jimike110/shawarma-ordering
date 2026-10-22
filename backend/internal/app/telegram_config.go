package app

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"time"

	"os"
)

type TelegramConfig struct {
	Enabled                                              bool
	BotToken, BotUsername, WebhookSecret, DispatchSecret string
	UpdateMode, APIIPv4                                  string
	// Client is injectable for isolated fake-Bot-API tests. Production always uses api.telegram.org.
	Client *http.Client
}

func loadTelegramConfig() TelegramConfig {
	return TelegramConfig{Enabled: os.Getenv("TELEGRAM_ENABLED") == "true", BotToken: os.Getenv("TELEGRAM_BOT_TOKEN"), BotUsername: os.Getenv("TELEGRAM_BOT_USERNAME"), WebhookSecret: os.Getenv("TELEGRAM_WEBHOOK_SECRET"), DispatchSecret: os.Getenv("TELEGRAM_DISPATCH_SECRET"), UpdateMode: os.Getenv("TELEGRAM_UPDATE_MODE"), APIIPv4: os.Getenv("TELEGRAM_API_IPV4")}
}

func (c *TelegramConfig) prepareTransport() error {
	if c.UpdateMode == "" {
		c.UpdateMode = "webhook"
	}
	if c.UpdateMode != "webhook" && c.UpdateMode != "long_polling" {
		return errors.New("TELEGRAM_UPDATE_MODE must be webhook or long_polling")
	}
	if c.APIIPv4 == "" {
		return nil
	}
	ip, err := netip.ParseAddr(c.APIIPv4)
	if err != nil || !ip.Is4() || !(netip.MustParsePrefix("149.154.160.0/20").Contains(ip) || netip.MustParsePrefix("91.108.4.0/22").Contains(ip)) {
		return errors.New("TELEGRAM_API_IPV4 must be an IPv4 address in Telegram's published ranges")
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	// A temporary, explicitly configured route. The HTTPS URL and TLS server name
	// stay api.telegram.org; no certificate verification is disabled.
	transport.Proxy = nil
	dialer := &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		if address != "api.telegram.org:443" {
			return nil, errors.New("unexpected Telegram destination")
		}
		return dialer.DialContext(ctx, "tcp4", net.JoinHostPort(ip.String(), "443"))
	}
	c.Client = &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return nil
}

func (c TelegramConfig) configured() bool {
	if !c.Enabled || c.BotToken == "" || len(c.WebhookSecret) < 32 || len(c.DispatchSecret) < 32 || len(c.BotUsername) < 5 || len(c.BotUsername) > 32 {
		return false
	}
	for _, r := range c.BotUsername {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_') {
			return false
		}
	}
	return true
}
