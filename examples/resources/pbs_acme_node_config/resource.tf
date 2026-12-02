# ACME settings of the PBS node: the account used for ordering and up to five
# domains for the certificate. Domains without a plugin use the built-in
# standalone HTTP-01 challenge (PBS must be reachable on port 80).
resource "pbs_acme_node_config" "this" {
  account = pbs_acme_account.letsencrypt.name

  domains = [
    {
      domain = "pbs.example.com"
      plugin = pbs_acme_plugin.cloudflare.plugin_id
    },
    {
      # Validate via a CNAME _acme-challenge.backup.example.com pointing to
      # _acme-challenge.backup.acme.example.net
      domain = "backup.example.com"
      alias  = "backup.acme.example.net"
      plugin = pbs_acme_plugin.cloudflare.plugin_id
    },
  ]
}
