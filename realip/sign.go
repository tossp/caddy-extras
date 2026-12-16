package realip

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

func (s Source) credentials() (string, string, error) {
	var idName, secretName string
	switch s.Provider {
	case "edgeone":
		idName, secretName = "TENCENTCLOUD_SECRET_ID", "TENCENTCLOUD_SECRET_KEY"
	case "esa":
		idName, secretName = "ALIBABA_CLOUD_ACCESS_KEY_ID", "ALIBABA_CLOUD_ACCESS_KEY_SECRET"
	default:
		return "", "", nil
	}
	id, secret := os.Getenv(idName), os.Getenv(secretName)
	if id == "" || secret == "" {
		return "", "", fmt.Errorf("set %s and %s for automatic updates", idName, secretName)
	}
	return id, secret, nil
}

func (s Source) request(ctx context.Context, now time.Time) (*http.Request, error) {
	id, secret, err := s.credentials()
	if err != nil {
		return nil, err
	}
	switch s.Provider {
	case "cloudflare":
		return http.NewRequestWithContext(ctx, http.MethodGet, "https://api.cloudflare.com/client/v4/ips", nil)
	case "edgeone":
		return edgeRequest(ctx, s.ZoneID, id, secret, now.UTC())
	case "esa":
		return esaRequest(ctx, s.SiteID, id, secret, now.UTC(), rand.Text())
	default:
		return nil, fmt.Errorf("no API for %s", s.Provider)
	}
}

func edgeRequest(ctx context.Context, zone, id, secret string, now time.Time) (*http.Request, error) {
	body, err := json.Marshal(struct{ ZoneId string }{zone})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://teo.tencentcloudapi.com/", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	stamp := strconv.FormatInt(now.Unix(), 10)
	date := now.Format(time.DateOnly)
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("X-TC-Action", "DescribeOriginACL")
	req.Header.Set("X-TC-Version", "2022-09-01")
	req.Header.Set("X-TC-Timestamp", stamp)

	const signed = "content-type;host;x-tc-action"
	canonical := canonicalRequest(req, signed, fmt.Sprintf("%x", sha256.Sum256(body)))
	scope := date + "/teo/tc3_request"
	message := fmt.Sprintf("TC3-HMAC-SHA256\n%s\n%s\n%x", stamp, scope, sha256.Sum256([]byte(canonical)))
	dateKey := mac([]byte("TC3"+secret), date)
	signingKey := mac(mac(dateKey, "teo"), "tc3_request")
	req.Header.Set("Authorization", fmt.Sprintf("TC3-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%x",
		id, scope, signed, mac(signingKey, message)))
	return req, nil
}

func esaRequest(ctx context.Context, site int64, id, secret string, now time.Time, nonce string) (*http.Request, error) {
	url := "https://esa.cn-hangzhou.aliyuncs.com/?SiteId=" + strconv.FormatInt(site, 10)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	emptyHash := fmt.Sprintf("%x", sha256.Sum256(nil))
	req.Header.Set("X-Acs-Action", "GetOriginProtection")
	req.Header.Set("X-Acs-Content-Sha256", emptyHash)
	req.Header.Set("X-Acs-Date", now.Format(time.RFC3339))
	req.Header.Set("X-Acs-Signature-Nonce", nonce)
	req.Header.Set("X-Acs-Version", "2024-09-10")

	const signed = "host;x-acs-action;x-acs-content-sha256;x-acs-date;x-acs-signature-nonce;x-acs-version"
	canonical := canonicalRequest(req, signed, emptyHash)
	message := fmt.Sprintf("ACS3-HMAC-SHA256\n%x", sha256.Sum256([]byte(canonical)))
	req.Header.Set("Authorization", fmt.Sprintf("ACS3-HMAC-SHA256 Credential=%s,SignedHeaders=%s,Signature=%x",
		id, signed, mac([]byte(secret), message)))
	return req, nil
}

func canonicalRequest(req *http.Request, signed, digest string) string {
	var headers strings.Builder
	for name := range strings.SplitSeq(signed, ";") {
		value := req.Header.Get(name)
		switch name {
		case "host":
			value = req.Host
		case "x-tc-action":
			// TC3 lowercases the action value. ACS3 preserves its case.
			value = strings.ToLower(value)
		}
		headers.WriteString(name + ":" + value + "\n")
	}
	return strings.Join([]string{req.Method, req.URL.Path, req.URL.RawQuery, headers.String(), signed, digest}, "\n")
}

func mac(key []byte, message string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(message)) // hash.Hash.Write never returns an error.
	return h.Sum(nil)
}
