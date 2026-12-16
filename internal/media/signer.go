package media

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/url"
	"strconv"
	"time"
)

type Signer struct {
	baseURL string
	key     []byte
	ttl     time.Duration
	now     func() time.Time
}

func NewSigner(publicBaseURL, signingKey string, ttl time.Duration) *Signer {
	return &Signer{
		baseURL: publicBaseURL,
		key:     []byte(signingKey),
		ttl:     ttl,
		now:     time.Now,
	}
}

func (s *Signer) TTL() time.Duration {
	return s.ttl
}

func (s *Signer) SignURL(mediaKey string) string {
	if mediaKey == "" {
		return ""
	}
	exp := s.now().Add(s.ttl).Unix()
	sig := s.compute(mediaKey, exp)
	q := url.Values{}
	q.Set("exp", strconv.FormatInt(exp, 10))
	q.Set("sig", sig)
	return fmt.Sprintf("%s/v1/media/%s?%s", s.baseURL, mediaKey, q.Encode())
}

func (s *Signer) SignOptionalURL(mediaKey *string) *string {
	if mediaKey == nil || *mediaKey == "" {
		return nil
	}
	signed := s.SignURL(*mediaKey)
	return &signed
}

func (s *Signer) Verify(mediaKey, expStr, sig string) bool {
	if err := ValidateKey(mediaKey); err != nil {
		return false
	}
	exp, err := strconv.ParseInt(expStr, 10, 64)
	if err != nil {
		return false
	}
	if s.now().Unix() > exp {
		return false
	}
	expected := s.compute(mediaKey, exp)
	return hmac.Equal([]byte(sig), []byte(expected))
}

func (s *Signer) compute(mediaKey string, exp int64) string {
	mac := hmac.New(sha256.New, s.key)
	mac.Write([]byte(mediaKey))
	mac.Write([]byte("|"))
	mac.Write([]byte(strconv.FormatInt(exp, 10)))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}
