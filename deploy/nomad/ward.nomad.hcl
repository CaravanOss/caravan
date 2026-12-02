# Runs the Ward agent on Nomad itself, configured by a file.
#
# To configure Ward in the web interface instead, drop the two templates and the
# --config argument, and give the task a persistent volume mounted on /data
# (host volume or CSI): the configuration and its encryption key live there.
#
# The configuration is stored in the Nomad Variable "nomad/jobs/ward" (key
# "config"); the Nomad token Ward uses is read from the key "nomad_token":
#
#   nomad var put nomad/jobs/ward config=@ward.hcl nomad_token=<token>
#
# Inside ward.hcl, listen on all interfaces and read the token from the
# environment:
#
#   agent   { listen = "0.0.0.0:8080" }
#   cluster "nomad" { token = env("NOMAD_TOKEN") }
job "ward" {
  type = "service"

  group "ward" {
    count = 1

    network {
      port "http" {
        to = 8080
      }
    }

    service {
      name     = "ward"
      port     = "http"
      provider = "nomad"

      check {
        type     = "http"
        path     = "/healthz"
        interval = "10s"
        timeout  = "2s"
      }
    }

    task "ward" {
      driver = "docker"

      config {
        image = "ghcr.io/ward-oss/ward:latest"
        args  = ["agent", "--config", "/local/ward.hcl", "--log-format", "json"]
        ports = ["http"]
      }

      template {
        destination = "local/ward.hcl"
        data        = <<-EOT
          {{ with nomadVar "nomad/jobs/ward" }}{{ .config }}{{ end }}
        EOT
      }

      template {
        destination = "secrets/env"
        env         = true
        data        = <<-EOT
          NOMAD_ADDR=http://{{ env "attr.unique.network.ip-address" }}:4646
          {{ with nomadVar "nomad/jobs/ward" }}NOMAD_TOKEN={{ .nomad_token }}{{ end }}
        EOT
      }

      resources {
        cpu    = 200
        memory = 256
      }
    }
  }
}
