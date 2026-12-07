# Runs the Caravan agent on Nomad itself, configured by a file.
#
# To configure Caravan in the web interface instead, drop the two templates and the
# --config argument, and give the task a persistent volume mounted on /data
# (host volume or CSI): the configuration and its encryption key live there.
#
# The configuration is stored in the Nomad Variable "nomad/jobs/caravan" (key
# "config"); the Nomad token Caravan uses is read from the key "nomad_token":
#
#   nomad var put nomad/jobs/caravan config=@caravan.hcl nomad_token=<token>
#
# Inside caravan.hcl, listen on all interfaces and read the token from the
# environment:
#
#   agent   { listen = "0.0.0.0:9090" }
#   cluster "nomad" { token = env("NOMAD_TOKEN") }
job "caravan" {
  type = "service"

  group "caravan" {
    count = 1

    network {
      port "http" {
        to = 9090
      }
    }

    service {
      name     = "caravan"
      port     = "http"
      provider = "nomad"

      check {
        type     = "http"
        path     = "/healthz"
        interval = "10s"
        timeout  = "2s"
      }
    }

    task "caravan" {
      driver = "docker"

      config {
        image = "ghcr.io/caravanoss/caravan:latest"
        args  = ["agent", "--config", "/local/caravan.hcl", "--log-format", "json"]
        ports = ["http"]
      }

      template {
        destination = "local/caravan.hcl"
        data        = <<-EOT
          {{ with nomadVar "nomad/jobs/caravan" }}{{ .config }}{{ end }}
        EOT
      }

      template {
        destination = "secrets/env"
        env         = true
        data        = <<-EOT
          NOMAD_ADDR=http://{{ env "attr.unique.network.ip-address" }}:4646
          {{ with nomadVar "nomad/jobs/caravan" }}NOMAD_TOKEN={{ .nomad_token }}{{ end }}
        EOT
      }

      resources {
        cpu    = 200
        memory = 256
      }
    }
  }
}
