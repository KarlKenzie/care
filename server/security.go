// security.go — password hashing, lock sa sabay-sabay nga click, ug pag-ihap sa sayop nga login (throttle).
package main

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/crypto/pbkdf2"
)

// ===========================================================================
// PASSWORDS — PBKDF2-HMAC-SHA256 nga naay asin (salt) matag user. Ang tinuod nga password wala gayud i-save.
// ===========================================================================

// hashPassword — himoong "pbkdf2_sha256$rounds$salt$hash" ang password.
func hashPassword(pw string) string {
	iters := cfg.Pbkdf2Iterations
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		panic(err)
	}
	dk := pbkdf2.Key([]byte(pw), salt, iters, 32, sha256.New)
	return fmt.Sprintf("pbkdf2_sha256$%d$%s$%s", iters, hex.EncodeToString(salt), hex.EncodeToString(dk))
}

// verifyPassword — sakto ba ang password batok sa gi-save nga hash? (Parehas ang format sa daan nga Python version,
// busa molihok gihapon ang tanang account nga naa na sa Neon.)
func verifyPassword(pw, stored string) bool {
	parts := strings.Split(stored, "$")
	switch parts[0] {
	case "pbkdf2_sha256":
		if len(parts) != 4 {
			return false
		}
		iters, err := strconv.Atoi(parts[1])
		if err != nil || iters < 1 {
			return false
		}
		salt, err := hex.DecodeString(parts[2])
		if err != nil {
			return false
		}
		dk := pbkdf2.Key([]byte(pw), salt, iters, 32, sha256.New)
		return subtle.ConstantTimeCompare([]byte(hex.EncodeToString(dk)), []byte(parts[3])) == 1
	case "legacy_sha256": // ang pinakaunang hash (salt:password) sa unang bersyon
		if len(parts) != 3 {
			return false
		}
		sum := sha256.Sum256([]byte(parts[1] + ":" + pw))
		return subtle.ConstantTimeCompare([]byte(hex.EncodeToString(sum[:])), []byte(parts[2])) == 1
	}
	return false
}

// needsRehash — kinahanglan ba i-hash pag-usab (daan ang format o gamay ang rounds)?
func needsRehash(stored string) bool {
	p := strings.Split(stored, "$")
	if p[0] != "pbkdf2_sha256" || len(p) < 2 {
		return true
	}
	iters, err := strconv.Atoi(p[1])
	return err != nil || iters < cfg.Pbkdf2Iterations
}

// ===========================================================================
// LOCKS — usa ka lock matag "ngalan". Kung duha ka click ang sabay para sa parehas nga ngalan (pananglitan
// parehas nga account), ang ikaduha maghulat sa una. Ang lahi nga ngalan dili maghulat sa usag usa.
// ===========================================================================

type keyEntry struct {
	mu    sync.Mutex
	users int // pila ka request ang naggamit o naghulat niini nga lock
}

type keyLocker struct {
	mu      sync.Mutex
	entries map[string]*keyEntry
}

func newKeyLocker() *keyLocker {
	return &keyLocker{entries: map[string]*keyEntry{}}
}

// locks — ang tanang locks sa program
var locks = newKeyLocker()

// Lock — i-lock ang `key`. Ibalik ang function nga tawagon aron i-unlock: `unlock := locks.Lock("acct:5"); defer unlock()`
func (k *keyLocker) Lock(key string) func() {
	k.mu.Lock()
	e := k.entries[key]
	if e == nil {
		e = &keyEntry{}
		k.entries[key] = e
	}
	e.users++
	k.mu.Unlock()

	e.mu.Lock()
	return func() {
		e.mu.Unlock()
		k.mu.Lock()
		e.users--
		if e.users == 0 {
			delete(k.entries, key)
		}
		k.mu.Unlock()
	}
}

// ===========================================================================
// THROTTLE — pag-ihap sa mga sayop nga login / request aron dili ma-spam
// ===========================================================================

// throttleCount — pila ka higayon ang `key` sulod sa miaging `windowSec` segundo.
func throttleCount(q Querier, key string, windowSec int64) (int, error) {
	return countRows(q, "SELECT COUNT(*) FROM throttle WHERE k=$1 AND t>$2", key, nowMs()-windowSec*1000)
}

// throttleHit — irekord nga nahitabo ang `key` karon.
func throttleHit(q Querier, key string) error {
	_, err := q.Exec("INSERT INTO throttle(k,t) VALUES($1,$2)", key, nowMs())
	return err
}
