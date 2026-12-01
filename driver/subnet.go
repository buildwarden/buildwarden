package driver

import (
	"crypto/rand"
	"math/big"
)

// WardenBaseNet is a /24 in the CGNAT range (100.64.0.0/10) which is
// reserved for carrier-grade NAT and unlikely to collide with user networks.
const WardenBaseNet = "100.64.87"

// ContainerBaseCIDR is WardenBaseNet as a network, the range the container
// driver allocates its per-build /29s from.
const ContainerBaseCIDR = WardenBaseNet + ".0/24"

var anumRunes = []rune("abcdefghijklmnopqrstuvwxyz0123456789")

// RandAlphaNum produces a cryptographically-random alphanumeric string.
func RandAlphaNum(n int) string {
	b := make([]rune, n)
	for i := range b {
		j, err := rand.Int(rand.Reader, big.NewInt(int64(len(anumRunes))))
		if err != nil {
			// Since Go 1.24 the standard library treats a failing crypto/rand
			// source as fatal, so this is not an ordinary failure, and an
			// error return would give every caller a case it cannot handle.
			panic(err) //nolint:forbidigo // a crypto/rand failure is fatal (Go 1.24+)
		}
		b[i] = anumRunes[j.Uint64()]
	}
	return string(b)
}
