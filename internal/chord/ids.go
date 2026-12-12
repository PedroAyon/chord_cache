package chord

import (
	"crypto/sha1"
	"encoding/hex"
	"math/big"
)

// idBits is m in the Chord paper: IDs are SHA-1 hashes, so the ring has 2^160 positions.
const idBits = 160

var ringSize = new(big.Int).Lsh(big.NewInt(1), idBits)

// HashID maps a node address or a file name to its position on the ring.
func HashID(s string) *big.Int {
	sum := sha1.Sum([]byte(s))
	return new(big.Int).SetBytes(sum[:])
}

func IDBytes(id *big.Int) []byte { return id.FillBytes(make([]byte, idBits/8)) }

func IDFromBytes(b []byte) *big.Int { return new(big.Int).SetBytes(b) }

func IDHex(id *big.Int) string { return hex.EncodeToString(IDBytes(id)) }

// ShortHex returns the first 4 bytes of an ID in hex, for display.
func ShortHex(id []byte) string { return hex.EncodeToString(id[:min(len(id), 4)]) }

// inOpen reports whether x lies in the circular interval (from, to).
func inOpen(x, from, to *big.Int) bool {
	switch from.Cmp(to) {
	case -1:
		return x.Cmp(from) > 0 && x.Cmp(to) < 0
	case 1:
		return x.Cmp(from) > 0 || x.Cmp(to) < 0
	default:
		return x.Cmp(from) != 0
	}
}

// inHalfOpen reports whether x lies in the circular interval (from, to].
func inHalfOpen(x, from, to *big.Int) bool {
	switch from.Cmp(to) {
	case -1:
		return x.Cmp(from) > 0 && x.Cmp(to) <= 0
	case 1:
		return x.Cmp(from) > 0 || x.Cmp(to) <= 0
	default:
		return true
	}
}

// fingerStart returns (id + 2^i) mod 2^m, the first ID covered by finger i.
func fingerStart(id *big.Int, i int) *big.Int {
	start := new(big.Int).Lsh(big.NewInt(1), uint(i))
	return start.Add(start, id).Mod(start, ringSize)
}
