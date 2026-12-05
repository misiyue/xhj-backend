package totp

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/pquerna/otp"
	otptotp "github.com/pquerna/otp/totp"
)

const (
	codePeriod = 30
	codeDigits = otp.DigitsSix
	codeAlgo   = otp.AlgorithmSHA1
)

// Config 谷歌验证器系统参数。用户密钥不放在这里。
type Config struct {
	Issuer        string
	Skew          uint
	EncryptKey    string
	RecoveryCount int
}

type RecoveryItem struct {
	Hash string `json:"hash"`
	Used bool   `json:"used"`
}

func (c Config) ready() error {
	if strings.TrimSpace(c.EncryptKey) == "" {
		return fmt.Errorf("未配置 totp.encryptKey，无法启用谷歌验证器")
	}
	return nil
}

func (c Config) skew() uint {
	if c.Skew > 5 {
		return 5
	}
	return c.Skew
}

func (c Config) recoveryCount() int {
	if c.RecoveryCount < 1 {
		return 10
	}
	if c.RecoveryCount > 20 {
		return 20
	}
	return c.RecoveryCount
}

func (c Config) issuer() string {
	issuer := strings.TrimSpace(c.Issuer)
	if issuer == "" {
		return "xhj app"
	}
	return issuer
}

// Generate 生成尚未入库的密钥和 otpauth 地址。算法保持 SHA1、6 位、30 秒。
func Generate(cfg Config, account string) (secret, otpauthURL string, err error) {
	if err = cfg.ready(); err != nil {
		return "", "", err
	}
	key, err := otptotp.Generate(otptotp.GenerateOpts{
		Issuer:      cfg.issuer(),
		AccountName: account,
		Period:      codePeriod,
		Digits:      codeDigits,
		Algorithm:   codeAlgo,
		SecretSize:  20,
	})
	if err != nil {
		return "", "", err
	}
	return key.Secret(), key.URL(), nil
}

// Validate 按配置的时间窗口校验 6 位动态码。
func Validate(cfg Config, code, secret string) bool {
	code = strings.TrimSpace(code)
	if len(code) != 6 {
		return false
	}
	ok, err := otptotp.ValidateCustom(code, secret, time.Now(), otptotp.ValidateOpts{
		Period:    codePeriod,
		Skew:      cfg.skew(),
		Digits:    codeDigits,
		Algorithm: codeAlgo,
	})
	return err == nil && ok
}

// Encrypt 用 AES-GCM 加密用户密钥或恢复代码。
func Encrypt(cfg Config, plaintext string) (string, error) {
	if err := cfg.ready(); err != nil {
		return "", err
	}
	block, err := aes.NewCipher(deriveKey(cfg.EncryptKey))
	if err != nil {
		return "", err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err = rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := aead.Seal(nonce, nonce, []byte(plaintext), nil)
	return base64.StdEncoding.EncodeToString(sealed), nil
}

// Decrypt 解密数据库中的 AES-GCM 密文。
func Decrypt(cfg Config, ciphertext string) (string, error) {
	if err := cfg.ready(); err != nil {
		return "", err
	}
	raw, err := base64.StdEncoding.DecodeString(ciphertext)
	if err != nil {
		return "", fmt.Errorf("谷歌验证器数据无法读取")
	}
	block, err := aes.NewCipher(deriveKey(cfg.EncryptKey))
	if err != nil {
		return "", err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(raw) < aead.NonceSize() {
		return "", fmt.Errorf("谷歌验证器数据无法读取")
	}
	nonce, sealed := raw[:aead.NonceSize()], raw[aead.NonceSize():]
	plain, err := aead.Open(nil, nonce, sealed, nil)
	if err != nil {
		return "", fmt.Errorf("谷歌验证器数据无法读取")
	}
	return string(plain), nil
}

func deriveKey(raw string) []byte {
	sum := sha256.Sum256([]byte(raw))
	return sum[:]
}

// NewRecoveryCodes 生成一组一次性恢复代码，返回明文和待入库的密文。
func NewRecoveryCodes(cfg Config) (plain []string, stored string, err error) {
	count := cfg.recoveryCount()
	items := make([]RecoveryItem, 0, count)
	plain = make([]string, 0, count)
	for i := 0; i < count; i++ {
		code, genErr := randomCode()
		if genErr != nil {
			return nil, "", genErr
		}
		plain = append(plain, formatCode(code))
		items = append(items, RecoveryItem{Hash: hashCode(code)})
	}
	raw, err := json.Marshal(items)
	if err != nil {
		return nil, "", err
	}
	stored, err = Encrypt(cfg, string(raw))
	return plain, stored, err
}

// ConsumeRecovery 核销一个未使用的恢复代码。匹配失败时 matched 为 false。
func ConsumeRecovery(cfg Config, encrypted, input string) (next string, matched bool, err error) {
	if strings.TrimSpace(encrypted) == "" {
		return "", false, nil
	}
	normalized := normalizeCode(input)
	if len(normalized) != 8 {
		return "", false, nil
	}
	plain, err := Decrypt(cfg, encrypted)
	if err != nil {
		return "", false, err
	}
	var items []RecoveryItem
	if err = json.Unmarshal([]byte(plain), &items); err != nil {
		return "", false, fmt.Errorf("恢复代码数据无法读取")
	}
	target := hashCode(normalized)
	for i := range items {
		if items[i].Used || items[i].Hash != target {
			continue
		}
		items[i].Used = true
		raw, marshalErr := json.Marshal(items)
		if marshalErr != nil {
			return "", false, marshalErr
		}
		next, err = Encrypt(cfg, string(raw))
		return next, err == nil, err
	}
	return "", false, nil
}

func randomCode() (string, error) {
	const alphabet = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	out := make([]byte, 8)
	for i, b := range buf {
		out[i] = alphabet[int(b)%len(alphabet)]
	}
	return string(out), nil
}

func formatCode(code string) string {
	return code[:4] + "-" + code[4:]
}

func normalizeCode(code string) string {
	code = strings.ToUpper(strings.TrimSpace(code))
	code = strings.ReplaceAll(code, "-", "")
	code = strings.ReplaceAll(code, " ", "")
	return code
}

func hashCode(code string) string {
	sum := sha256.Sum256([]byte(normalizeCode(code)))
	return fmt.Sprintf("%x", sum)
}
