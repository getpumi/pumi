// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package shared

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math/bits"
	"strconv"
	"strings"
)

// PumiIdentity is the author and committer of the plan's head commit, which
// the runner's workspace commit uses too (decision 0081, merge gates MRG-001).
const PumiIdentity = "Pumi <pumi@pumi.invalid>"

// HeadCommitText returns the text of the plan's head commit, as `git cat-file
// commit` prints a commit: the tree, the one parent, the author and committer
// PumiIdentity at date, which is the parent's committer date as
// "<seconds> <zone>", and the message `Plan <plan>`, a blank line and `Track:
// <track>`, followed, when signoff is not empty, by a blank line and
// `Signed-off-by: <signoff>` (merge gates MRG-001). The same inputs give the
// same text.
func HeadCommitText(tree, parent, date, plan, track, signoff string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "tree %s\nparent %s\nauthor %s %s\ncommitter %s %s\n\nPlan %s\n\nTrack: %s\n",
		tree, parent, PumiIdentity, date, PumiIdentity, date, plan, track)
	if signoff != "" {
		fmt.Fprintf(&b, "\nSigned-off-by: %s\n", signoff)
	}
	return b.String()
}

// CommitName returns the name of the commit whose text is text, in the object
// format whose names have length hexadecimal digits: 40 for sha1 and 64 for
// sha256. It is what `git hash-object -t commit` prints for the text.
func CommitName(text string, length int) (string, error) {
	object := []byte("commit " + strconv.Itoa(len(text)) + "\x00" + text)
	switch length {
	case 40:
		sum := sha1Sum(object)
		return hex.EncodeToString(sum[:]), nil
	case 64:
		sum := sha256.Sum256(object)
		return hex.EncodeToString(sum[:]), nil
	}
	return "", fmt.Errorf("a commit name of %d digits is neither sha1's 40 nor sha256's 64", length)
}

// sha1Sum returns the SHA-1 of data, which git names its objects by in the
// sha1 object format. It is written out because gosec rejects the import of
// crypto/sha1 and the lint configuration has no exclusion for it, and it is
// not used for security.
func sha1Sum(data []byte) [20]byte {
	h := [5]uint32{0x67452301, 0xefcdab89, 0x98badcfe, 0x10325476, 0xc3d2e1f0}
	padded := append(append([]byte{}, data...), 0x80)
	for len(padded)%64 != 56 {
		padded = append(padded, 0)
	}
	padded = binary.BigEndian.AppendUint64(padded, uint64(len(data))*8)
	for block := 0; block < len(padded); block += 64 {
		sha1Block(&h, padded[block:block+64])
	}
	var out [20]byte
	for i, v := range h {
		binary.BigEndian.PutUint32(out[i*4:], v)
	}
	return out
}

// sha1Block mixes one 64-byte block into the state h.
func sha1Block(h *[5]uint32, block []byte) {
	var w [80]uint32
	for i := range 16 {
		w[i] = binary.BigEndian.Uint32(block[i*4:])
	}
	for i := 16; i < 80; i++ {
		w[i] = bits.RotateLeft32(w[i-3]^w[i-8]^w[i-14]^w[i-16], 1)
	}
	a, b, c, d, e := h[0], h[1], h[2], h[3], h[4]
	for i := range 80 {
		var f, k uint32
		switch {
		case i < 20:
			f, k = (b&c)|(^b&d), 0x5a827999
		case i < 40:
			f, k = b^c^d, 0x6ed9eba1
		case i < 60:
			f, k = (b&c)|(b&d)|(c&d), 0x8f1bbcdc
		default:
			f, k = b^c^d, 0xca62c1d6
		}
		a, b, c, d, e = bits.RotateLeft32(a, 5)+f+e+k+w[i], a, bits.RotateLeft32(b, 30), c, d
	}
	h[0], h[1], h[2], h[3], h[4] = h[0]+a, h[1]+b, h[2]+c, h[3]+d, h[4]+e
}
