# A small web server. Change the message or the count in envs/dev.vars.hcl,
# commit, and watch Caravan show the difference.
variable "count" {
  type    = number
  default = 1
}

variable "message" {
  type    = string
  default = "Hello from Caravan!"
}

job "hello" {
  type = "service"

  group "web" {
    count = var.count

    network {
      port "http" {
        to = 8080
      }
    }

    update {
      max_parallel     = 1
      min_healthy_time = "5s"
      healthy_deadline = "2m"
    }

    task "server" {
      driver = "docker"

      config {
        image = "hashicorp/http-echo:1.0"
        args  = ["-listen=:8080", "-text=${var.message}"]
        ports = ["http"]
      }

      resources {
        cpu    = 50
        memory = 32
      }
    }
  }
}
