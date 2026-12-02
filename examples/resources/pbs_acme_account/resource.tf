# Let's Encrypt production account. Setting tos_url means agreeing to the
# terms of service; the current URL is published in the directory's metadata:
#   curl -s https://acme-v02.api.letsencrypt.org/directory | jq -r .meta.termsOfService
resource "pbs_acme_account" "letsencrypt" {
  name      = "letsencrypt"
  contact   = ["admin@example.com"]
  directory = "https://acme-v02.api.letsencrypt.org/directory"
  tos_url   = var.letsencrypt_tos_url
}

# Account at a CA that requires External Account Binding (EAB), e.g. ZeroSSL
resource "pbs_acme_account" "zerossl" {
  name         = "zerossl"
  contact      = ["admin@example.com", "pki@example.com"]
  directory    = "https://acme.zerossl.com/v2/DV90"
  eab_kid      = var.zerossl_eab_kid
  eab_hmac_key = var.zerossl_eab_hmac_key
}

variable "letsencrypt_tos_url" {
  type        = string
  description = "Terms of service URL of Let's Encrypt that you agree to."
}

variable "zerossl_eab_kid" {
  type      = string
  sensitive = true
}

variable "zerossl_eab_hmac_key" {
  type      = string
  sensitive = true
}
