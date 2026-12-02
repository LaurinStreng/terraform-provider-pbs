# List the ACME directories PBS knows about (e.g. Let's Encrypt production and staging)
data "pbs_acme_directories" "all" {}

locals {
  # Map of directory name => URL
  acme_directories = { for d in data.pbs_acme_directories.all.directories : d.name => d.url }
}

output "acme_directories" {
  value = local.acme_directories
}
