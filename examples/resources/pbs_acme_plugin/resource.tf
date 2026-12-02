# DNS-01 challenge plugin for Cloudflare. "api" is the acme.sh DNS API name,
# "data" holds the variables that DNS API expects (here a scoped API token
# with Zone:DNS:Edit permission).
resource "pbs_acme_plugin" "cloudflare" {
  plugin_id = "cloudflare"
  api       = "cf"
  data = {
    CF_Token      = var.cloudflare_api_token
    CF_Account_ID = var.cloudflare_account_id
  }

  # Wait longer before asking the CA to validate, for DNS with slow propagation
  validation_delay = 60
}

variable "cloudflare_api_token" {
  type      = string
  sensitive = true
}

variable "cloudflare_account_id" {
  type = string
}
