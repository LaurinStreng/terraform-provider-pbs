# Read a single ACME plugin. Its data (DNS API credentials) is sensitive.
data "pbs_acme_plugin" "cloudflare" {
  plugin_id = "cloudflare"
}

# Reuse an existing plugin in the node configuration
resource "pbs_acme_node_config" "this" {
  account = "letsencrypt"

  domains = [
    {
      domain = "pbs.example.com"
      plugin = data.pbs_acme_plugin.cloudflare.plugin_id
    },
  ]
}
