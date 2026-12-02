# List the names of all registered ACME accounts
data "pbs_acme_accounts" "all" {}

output "acme_account_names" {
  value = data.pbs_acme_accounts.all.names
}
