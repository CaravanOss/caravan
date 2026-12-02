# Example Ward configuration.
#
#   ward agent --config examples/ward.hcl
#
# Secrets are read from the environment with env("NAME") so they never need to
# be written in this file.

agent {
  listen        = "127.0.0.1:8080"
  data_dir      = ".ward"
  poll_interval = "3m"

  # Uncomment to require a token for the UI, the CLI and the API.
  # api_token = env("WARD_API_TOKEN")

  # Uncomment to verify Git webhooks (POST /api/v1/webhooks/git).
  # webhook_secret = env("WARD_WEBHOOK_SECRET")
}

# The Nomad cluster managed by this agent. Unset values fall back to the
# standard NOMAD_ADDR, NOMAD_TOKEN, NOMAD_REGION... environment variables.
cluster "local" {
  address = "http://127.0.0.1:4646"
  # token = env("NOMAD_TOKEN")
}

# Credentials for private repositories, matched by URL.
# repository "deploy" {
#   url      = "https://github.com/acme/deploy.git"
#   username = "ward"
#   password = env("GITHUB_TOKEN")
# }

# Deploys examples/apps/hello from this repository.
application "hello" {
  source {
    repo      = "https://github.com/Ward-Oss/ward.git"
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
