# Signify root certificates

`roots.pem` holds the two public authorities that sign the certificates of Hue
Bridges. `hue-deckd` embeds it to check a Bridge before pairing. It holds no
private keys.

| Name | SHA-256 | Expires |
|---|---|---|
| `root-bridge` | `f0bd8e6509e82f774d63bc009d5388c969fe3dcf7d6d541d6351b72b898d8acf` | 2038-01-19 |
| `Hue Root CA 01` | `d8b89448b2af8e1676185ac07219ee9dcbc8f01c122a026a2a4b7b5cfe0328b8` | 2050-12-31 |

## Origin

Signify documents them in
[Using HTTPS](https://developers.meethue.com/develop/application-design-guidance/using-https/),
which needs a free developer account. The file here was copied on 2026-12-26 from
the [openHAB Hue binding](https://github.com/openhab/openhab-addons/blob/f0d1a26ba07ac2bea5da6751ee9924e3ac77c046/bundles/org.openhab.binding.hue/src/main/resources/huebridge_cacert.pem)
and has not been compared with the page of Signify.

- `root-bridge` verified the certificate of a real Bridge (model BSB002).
- `Hue Root CA 01` has not been checked against a Bridge. The same certificate is
  in the public projects `codycodes/terraform-provider-hue` and
  `m8-t/kiosk-home`.

## Generate

Run this from the root of the repository:

```sh
curl -fsSL https://raw.githubusercontent.com/openhab/openhab-addons/f0d1a26ba07ac2bea5da6751ee9924e3ac77c046/bundles/org.openhab.binding.hue/src/main/resources/huebridge_cacert.pem |
  tr -d '\r' |
  sed -n '/BEGIN CERTIFICATE/,/END CERTIFICATE/p' > internal/hue/roots.pem
```

To use the certificates from Signify instead, save both, one after the other, in
`internal/hue/roots.pem`.

## Check

`go test ./internal/hue` compares the certificates with the fingerprints in
`certificate_test.go`. To print them:

```sh
openssl crl2pkcs7 -nocrl -certfile internal/hue/roots.pem |
  openssl pkcs7 -print_certs |
  awk '/BEGIN/ {c=1} c {pem = pem $0 "\n"} /END/ {
    cmd = "openssl x509 -noout -subject -enddate -fingerprint -sha256"
    printf "%s", pem | cmd; close(cmd); pem = ""; c = 0 }'
```

If Signify adds or replaces a certificate, update the fingerprints in the test, in
`certificate.go` and in this file.
