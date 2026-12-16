package realip

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"
)

var cloudClient = &http.Client{
	Timeout:       15 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

var errDisabled = errors.New("origin protection disabled")

func (r *rule) watch(ctx context.Context, logger *slog.Logger, client *http.Client) {
	for ctx.Err() == nil {
		delay := time.Duration(r.Refresh)
		if err := r.update(ctx, client); err != nil {
			if ctx.Err() != nil {
				return
			}
			logger.Warn("real_ip proxy range update failed", "provider", r.Provider, "error", err)
			delay = time.Minute
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}

func (r *rule) update(ctx context.Context, client *http.Client) error {
	req, err := r.request(ctx, time.Now())
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("request failed: %w", err)
	}
	body, readErr := io.ReadAll(resp.Body)
	if err := resp.Body.Close(); err != nil {
		return err
	}
	if readErr != nil {
		return readErr
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("API returned HTTP %d", resp.StatusCode)
	}
	addresses, err := currentAddresses(r.Provider, body)
	if err != nil {
		if errors.Is(err, errDisabled) {
			r.current.Store(nil)
		}
		return err
	}
	if len(addresses) == 0 {
		return errors.New("empty current proxy range list")
	}
	prefixes, err := parseRanges(addresses)
	if err != nil {
		return errors.New("invalid proxy range in API response")
	}
	// Keep the last complete result through one missed refresh, never indefinitely.
	interval := time.Duration(r.Refresh)
	r.current.Store(&allowlist{prefixes: prefixes, expires: time.Now().Add(interval).Add(interval)})
	return nil
}

type addresses struct {
	IPv4, IPv6 []string
}

// Only the effective list grants trust. Planned changes require separate action
// by the site owner and must not authorize a new network ahead of activation.
func currentAddresses(provider string, body []byte) ([]string, error) {
	var current addresses
	switch provider {
	case "cloudflare":
		var data struct {
			Success bool
			Result  struct {
				IPv4 []string `json:"ipv4_cidrs"`
				IPv6 []string `json:"ipv6_cidrs"`
			}
		}
		if err := json.Unmarshal(body, &data); err != nil || !data.Success {
			return nil, errors.New("invalid Cloudflare IP response")
		}
		current = addresses{data.Result.IPv4, data.Result.IPv6}
	case "edgeone":
		var data struct {
			Response struct {
				Error         *struct{}
				OriginACLInfo struct {
					Status           string
					CurrentOriginACL struct{ EntireAddresses addresses }
				}
			}
		}
		if err := json.Unmarshal(body, &data); err != nil || data.Response.Error != nil {
			return nil, errors.New("DescribeOriginACL failed")
		}
		info := data.Response.OriginACLInfo
		if info.Status == "offline" {
			return nil, errDisabled
		}
		if info.Status != "online" {
			return nil, errors.New("EdgeOne origin protection not online")
		}
		current = info.CurrentOriginACL.EntireAddresses
	case "esa":
		var data struct {
			Code               string
			OriginProtection   string
			CurrentIPWhitelist addresses
		}
		if err := json.Unmarshal(body, &data); err != nil || data.Code != "" {
			return nil, errors.New("GetOriginProtection failed")
		}
		if data.OriginProtection == "off" {
			return nil, errDisabled
		}
		if data.OriginProtection != "on" {
			return nil, errors.New("missing ESA origin protection status")
		}
		current = data.CurrentIPWhitelist
	}
	return append(current.IPv4, current.IPv6...), nil
}
