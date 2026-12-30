// Package testaccount recognises accounts that are not customers.
package testaccount

import "strings"

// plusTags mark eval and fixture accounts that use a real mail domain.
var plusTags = []string{
	"+goalacne1003",
	"+nolabel1003",
	"+fe53test1003",
	"+dadiarytest0925",
}

// IsTestDomain reports an address on a domain that is clearly not a customer's:
// example.com / example.org / example.net and their subdomains, example.test,
// test.com, dadiary.test, localhost, and any .test or .localhost TLD. An address
// without a local part and a domain counts too. There is no qa- local-part
// convention in this repo, so those addresses are kept.
func IsTestDomain(email string) bool {
	email = strings.ToLower(strings.TrimSpace(email))
	at := strings.LastIndex(email, "@")
	if at <= 0 || at == len(email)-1 {
		return true
	}
	domain := email[at+1:]
	switch domain {
	case "example.com", "example.org", "example.net", "example.test", "test.com", "dadiary.test", "localhost":
		return true
	}
	if strings.HasSuffix(domain, ".example.com") || strings.HasSuffix(domain, ".example.org") || strings.HasSuffix(domain, ".example.net") {
		return true
	}
	return strings.HasSuffix(domain, ".test") || strings.HasSuffix(domain, ".localhost")
}

// IsTestAccount is IsTestDomain or one of the known plus-address test tags.
func IsTestAccount(email string) bool {
	if IsTestDomain(email) {
		return true
	}
	email = strings.ToLower(email)
	for _, tag := range plusTags {
		if strings.Contains(email, tag) {
			return true
		}
	}
	return false
}
