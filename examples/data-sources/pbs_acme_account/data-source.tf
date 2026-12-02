# Read an ACME account, e.g. one registered outside Terraform
data "pbs_acme_account" "letsencrypt" {
  name = "letsencrypt"
}

output "acme_account_status" {
  value = data.pbs_acme_account.letsencrypt.status
}

output "acme_account_contact" {
  value = data.pbs_acme_account.letsencrypt.contact
}
