package cryptolab

import (
	"context"
	"crypto/rand"
	"fmt"
	"math/big"
	"strconv"
	"strings"
)

func init() {
	Register(OpSpec{
		ID:       "uuid_token_generate",
		Category: CategoryData,
		Name:     "UUID / NanoID / Random Token",
		Summary:  "Generate cryptographic UUIDv4, NanoID (21 chars), or high-entropy random password tokens.",
		Params: []ParamSpec{
			{
				Key:     "kind",
				Label:   "Format",
				Kind:    ParamSelect,
				Default: "uuid4",
				Options: []ParamOption{
					{Value: "uuid4", Label: "UUIDv4 (Standard)"},
					{Value: "uuid4_upper", Label: "UUIDv4 (UPPERCASE)"},
					{Value: "uuid4_compact", Label: "UUIDv4 (Compact 32-hex)"},
					{Value: "nanoid_21", Label: "NanoID (21 chars)"},
					{Value: "password_24", Label: "Strong Password (24 chars)"},
					{Value: "hex_32", Label: "Random 256-bit Hex"},
				},
			},
			{
				Key:     "count",
				Label:   "Batch Count",
				Kind:    ParamInt,
				Default: "1",
			},
			{
				Key:     "append_input",
				Label:   "Prepend Existing Input",
				Kind:    ParamBool,
				Default: "false",
			},
		},
	}, func(_ context.Context, input []byte, params map[string]string) ([]byte, error) {
		kind := strings.TrimSpace(params["kind"])
		if kind == "" {
			kind = "uuid4"
		}
		count, err := strconv.Atoi(strings.TrimSpace(params["count"]))
		if err != nil || count < 1 {
			count = 1
		}
		if count > 1000 {
			count = 1000
		}
		lines := make([]string, 0, count)
		for i := 0; i < count; i++ {
			switch kind {
			case "uuid4_upper":
				lines = append(lines, strings.ToUpper(genCryptoUUIDv4()))
			case "uuid4_compact":
				lines = append(lines, strings.ReplaceAll(genCryptoUUIDv4(), "-", ""))
			case "nanoid_21":
				lines = append(lines, genCryptoAlphabet(21, "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ_abcdefghijklmnopqrstuvwxyz-"))
			case "password_24":
				lines = append(lines, genCryptoAlphabet(24, "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789!@#$%^&*()-_=+"))
			case "hex_32":
				b := make([]byte, 32)
				_, _ = rand.Read(b)
				lines = append(lines, fmt.Sprintf("%x", b))
			default:
				lines = append(lines, genCryptoUUIDv4())
			}
		}
		generated := strings.Join(lines, "\n")
		if strings.EqualFold(strings.TrimSpace(params["append_input"]), "true") && len(input) > 0 {
			return []byte(strings.TrimRight(string(input), "\n") + "\n" + generated), nil
		}
		return []byte(generated), nil
	})
}

func genCryptoUUIDv4() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func genCryptoAlphabet(n int, alphabet string) string {
	out := make([]byte, n)
	maxIdx := big.NewInt(int64(len(alphabet)))
	for i := range out {
		v, err := rand.Int(rand.Reader, maxIdx)
		if err != nil {
			out[i] = alphabet[i%len(alphabet)]
			continue
		}
		out[i] = alphabet[v.Int64()]
	}
	return string(out)
}
