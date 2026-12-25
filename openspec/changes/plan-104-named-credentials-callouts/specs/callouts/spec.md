# Spec: callouts

## ADDED Requirements

### Requirement: Build the request from a credential

A callout SHALL name a Named Credential as `callout:<Name>`, followed by nothing or by text starting with `/` or `?`.

- **URL.** Only the path and query of the credential's URL SHALL be extended. The scheme, host and port of the final URL SHALL equal the credential's. A missing credential, or one with `calloutStatus` `Disabled`, SHALL fail the callout.
- **Principal.** A `SecuredEndpoint` callout SHALL use the principal the running user may use with the lowest `sequenceNumber`. Without one the callout SHALL fail naming the External Credential.
- **Headers.** Named Credential headers SHALL come before External Credential headers and override headers of the same name. Header formulas SHALL be evaluated in Go and SHALL know only text, `&`, `$Credential` merge fields, BLOB and BASE64ENCODE. Caller headers and body SHALL use merge fields only when the matching flag is set.
- **Refused headers.** A name or value with CR, LF or NUL, and the names `Host`, `Content-Length`, `Transfer-Encoding`, `Connection`, `TE`, `Upgrade` and `Proxy-*`, SHALL be refused from any source.
- **Authorization.** With `generateAuthorizationHeader` on, the runtime SHALL set `Authorization` and SHALL refuse another one. `Basic` and legacy `Password` SHALL send Basic. `Oauth` SHALL fetch a client-credentials token through the same guarded client and cache it by tenant, credential, principal and revision; a changed secret SHALL never reuse a cached token.

#### Scenario: path moves the host

- **WHEN** a caller asks for `callout:X@evil.example` or `callout:X//evil.example`
- **THEN** the callout fails and no connection is made.

#### Scenario: header injection

- **WHEN** a header formula's value contains CR LF
- **THEN** the callout fails and no request is sent.

### Requirement: Reach only allowed addresses

- **Address rule.** Unless `SALESCOMPEL_CALLOUT_ALLOW` lists a range holding it, every address actually dialed SHALL be global unicast and outside the IANA special-purpose ranges after unmapping IPv4-in-IPv6 forms, and SHALL NOT be Azure's virtual host address 168.63.129.16. A host name listed exactly opens, beyond public addresses, only the private ranges 10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16, 100.64.0.0/10 and fc00::/7, without the metadata services 100.100.100.200, fd00:ec2::/32 and fd20:ce::254.
- **Transport.** Callouts SHALL use `https` with TLS 1.2 or later and certificate checks, on ports 80, 443 or 1024 to 65535; `http` only to allowlisted hosts. They SHALL use no proxy and SHALL NOT follow redirects.
- **Token requests.** The token request SHALL follow the same rule.

#### Scenario: DNS changes its answer

- **WHEN** a host name resolves to a public address when checked and to 127.0.0.1 when dialed
- **THEN** the connection is refused.

#### Scenario: proxy variables

- **WHEN** `HTTP_PROXY` and `HTTPS_PROXY` are set in the server's environment
- **THEN** callouts ignore them.

### Requirement: Limit callouts

- **Time.** A callout SHALL have one deadline over DNS, connect, TLS, headers and body: 10 s by default, 1 ms to 120 s per callout, 120 s in total for the callouts that share a budget.
- **Size.** Request and decoded response SHALL be at most 12 MB, response headers at most 64 KiB. A larger response SHALL fail and SHALL NOT be cut short.
- **Count.** At most 100 callouts SHALL share a budget, and at most 20 SHALL run at once per tenant in a server process; one more SHALL fail at once.
- **Errors.** An error SHALL name the credential, the method, the status and a kind, and SHALL NOT hold the query string, a header, a body or a token response.

#### Scenario: a slow endpoint

- **WHEN** an endpoint sends one byte at a time past the deadline
- **THEN** the callout fails with kind `timeout`.
