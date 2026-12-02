# List all ACME challenge plugins (without their credentials)
data "pbs_acme_plugins" "all" {}

output "dns_plugin_ids" {
  value = [for p in data.pbs_acme_plugins.all.plugins : p.plugin_id if p.type == "dns"]
}
