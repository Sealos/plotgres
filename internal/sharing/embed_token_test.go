package sharing

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

const (
	testKeyID  = "0b9d8c7a-6e5f-4d3c-8b2a-190807060504"
	testSecret = "plotgres_embed_for-this-test-and-nothing-else"
)

func tokenOf(claims string) string {
	encode := base64.RawURLEncoding.EncodeToString
	content := encode([]byte(`{"alg":"HS256","kid":"`+testKeyID+`"}`)) + "." + encode([]byte(claims))
	mac := hmac.New(sha256.New, []byte(testSecret))
	mac.Write([]byte(content))
	return content + "." + encode(mac.Sum(nil))
}

// A claim can be there once, and only as it is written. Otherwise the last one would win without a word.
func TestClaimsAreExact(t *testing.T) {
	now := time.Now()
	read := func(claims string) (embedClaims, error) {
		opened, err := openToken(tokenOf(strings.ReplaceAll(claims, "TIMES", fmt.Sprintf(`"iat":%d,"exp":%d`, now.Unix(), now.Unix()+60))))
		if err != nil {
			t.Fatal(err)
		}
		return opened.verify([]byte(testSecret), now)
	}
	if got, err := read(`{"embed":"e","filters":{"customer":"ada","Customer":12345678901234567890},TIMES}`); err != nil || got.Filters["customer"][0] != "ada" || got.Filters["Customer"][0] != "12345678901234567890" {
		t.Errorf("good claims: %v, %v", got, err)
	}
	for _, claims := range []string{
		`{"embed":"e","filters":{"customer":"ada"},"filters":{"customer":"bob"},TIMES}`,
		`{"embed":"e","filters":{"customer":"ada","customer":"bob"},TIMES}`,
		`{"embed":"e","filters":{"customer":"ada"},"Filters":{"customer":"bob"},TIMES}`,
		`{"embed":"e","FILTERS":{"customer":"ada"},TIMES}`,
		`{"embed":"e","embed":"f","filters":{"customer":"ada"},TIMES}`,
		`{"embed":"e","filters":{"customer":"ada"},TIMES,"exp":9999999999}`,
		`{"embed":"e","filters":{"customer":"ada"},TIMES,"Exp":9999999999}`,
		`{"embed":"e","filters":{"customer":"ada"},"sub":"a","sub":"b",TIMES}`,
		`{"embed":"e","filters":{"customer":"ada"},TIMES} {}`,
	} {
		if got, err := read(claims); err == nil || !strings.HasPrefix(err.Error(), "the claims are wrong") {
			t.Errorf("%s: %v, %v", claims, got, err)
		}
	}
}

func TestTheGuideNamesTheLongestToken(t *testing.T) {
	if _, err := openToken(strings.Repeat("a", maxEmbedToken+1)); err == nil || !strings.Contains(err.Error(), "8193 characters") {
		t.Errorf("a token that is too long: %v", err)
	}
	if _, err := openToken(strings.Repeat("a", maxEmbedToken)); err == nil || strings.Contains(err.Error(), "characters") {
		t.Errorf("the longest token: %v", err)
	}
	guide, err := os.ReadFile("../../docs/embedding.md")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(guide), "8,192 characters") < 2 {
		t.Error("docs/embedding.md does not name the limit where the token is described and among the problems")
	}
}
