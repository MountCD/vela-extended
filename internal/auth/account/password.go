package account

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"strings"

	"golang.org/x/crypto/argon2"
)

const passwordPrefix = "$argon2id$v=19$m=65536,t=3,p=4$" // #nosec G101 -- public PHC algorithm parameters

func newPasswordHash(password string) string {
	salt := make([]byte, 16)
	rand.Read(salt)
	hash := argon2.IDKey([]byte(password), salt, 3, 64*1024, 4, 32)
	return passwordPrefix + base64.RawStdEncoding.EncodeToString(salt) + "$" + base64.RawStdEncoding.EncodeToString(hash)
}

func checkPassword(password, encoded string) bool {
	value, known := strings.CutPrefix(encoded, passwordPrefix)
	saltText, hashText, complete := strings.Cut(value, "$")
	salt, saltErr := base64.RawStdEncoding.DecodeString(saltText)
	hash, hashErr := base64.RawStdEncoding.DecodeString(hashText)
	valid := known && complete && saltErr == nil && hashErr == nil && len(salt) == 16 && len(hash) == 32
	if !valid {
		// Keep the cost of checking an unknown account equal to a known account.
		salt = make([]byte, 16)
		hash = make([]byte, 32)
	}
	actual := argon2.IDKey([]byte(password), salt, 3, 64*1024, 4, 32)
	return subtle.ConstantTimeCompare(actual, hash) == 1 && valid
}
