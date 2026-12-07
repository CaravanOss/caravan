# Example Caravan configuration.
#
#   caravan agent --config examples/caravan.hcl
#
# Secrets are read from the environment with env("NAME") so they never need to
# be written in this file.

agent {
  listen        = "127.0.0.1:9090"
  data_dir      = ".caravan"
  poll_interval = "3m"

  # Uncomment to require a token for the UI, the CLI and the API.
  # api_token = env("CARAVAN_API_TOKEN")

  # Uncomment to verify Git webhooks (POST /api/v1/webhooks/git).
  # webhook_secret = env("CARAVAN_WEBHOOK_SECRET")

  # Address of the UI, used for links in notifications and commit statuses.
  # external_url = "https://caravan.example.com"

  # Uncomment to require a bearer token on /metrics.
  # metrics_token = env("CARAVAN_METRICS_TOKEN")
}

# The Nomad cluster managed by this agent. Unset values fall back to the
# standard NOMAD_ADDR, NOMAD_TOKEN, NOMAD_REGION... environment variables.
cluster "local" {
  address = "http://127.0.0.1:4646"
  # token = env("NOMAD_TOKEN")       # see deploy/nomad/caravan.policy.hcl

  # With TLS: the CA that signed Nomad's certificate, and the name to check
  # when the address is not listed in that certificate.
  # ca_cert         = "/etc/caravan/nomad-ca.pem"
  # tls_server_name = "server.global.nomad"
}

# Credentials for private repositories, matched by URL.
# repository "deploy" {
#   url      = "https://github.com/acme/deploy.git"
#   username = "caravan"
#   password = env("GITHUB_TOKEN")
#
#   # Show each sync as a status on the commit (GitHub, GitLab, Gitea, Forgejo).
#   commit_status {
#     token = env("GITHUB_STATUS_TOKEN")
#   }
# }

# Messages to a chat or to any HTTP endpoint.
# notification "team" {
#   type   = "slack"                     # slack, discord or webhook
#   url    = env("SLACK_WEBHOOK_URL")
#   events = ["sync.failed", "health.degraded", "health.recovered"]
# }

# Deploys examples/apps/hello from this repository.
application "hello" {
  source {
    repo      = "https://github.com/CaravanOss/caravan.git"
    revision  = "main"
    path      = "examples/apps/hello"
    var_files = ["envs/dev.vars.hcl"]
  }

  destination {
    namespace = "hello"
  }

  sync_policy {
    create_namespace = true

    # Remove the comments to deploy every new commit automatically.
    # automated {
    #   prune     = true
    #   self_heal = true
    # }
  }
}
