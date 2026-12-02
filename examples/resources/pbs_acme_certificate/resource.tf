# End-to-end example: a Let's Encrypt certificate for the PBS web interface and
# API, validated through Cloudflare DNS.

# 1. Register a Let's Encrypt account. Setting tos_url means agreeing to the
#    terms of service (see the directory's meta.termsOfService).
resource "pbs_acme_account" "letsencrypt" {
  name      = "letsencrypt"
  contact   = ["admin@example.com"]
  directory = "https://acme-v02.api.letsencrypt.org/directory"
  tos_url   = var.letsencrypt_tos_url
}

# 2. DNS-01 challenge plugin for Cloudflare.
resource "pbs_acme_plugin" "cloudflare" {
  plugin_id = "cloudflare"
  api       = "cf"
  data = {
    CF_Token = var.cloudflare_api_token
  }
}

# 3. Tell the node which account and domain(s) to use.
resource "pbs_acme_node_config" "this" {
  account = pbs_acme_account.letsencrypt.name

  domains = [
    {
      domain = "pbs.example.com"
      plugin = pbs_acme_plugin.cloudflare.plugin_id
    },
  ]
}

# 4. Order the certificate. PBS renews it automatically before it expires;
#    changing the triggers orders a new one, so a changed account or domain
#    list takes effect immediately. Destroying the resource reverts PBS to its
#    self-signed certificate.
resource "pbs_acme_certificate" "this" {
  triggers = {
    account = pbs_acme_node_config.this.account
    domains = jsonencode(pbs_acme_node_config.this.domains)
  }
}

output "certificate_fingerprint" {
  description = "Use this fingerprint for clients that pin the PBS certificate."
  value       = pbs_acme_certificate.this.fingerprint
}

output "certificate_not_after" {
  value = pbs_acme_certificate.this.not_after
}

variable "letsencrypt_tos_url" {
  type        = string
  description = "Terms of service URL of Let's Encrypt that you agree to."
}

variable "cloudflare_api_token" {
  type      = string
  sensitive = true
}
