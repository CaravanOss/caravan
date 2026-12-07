# caravan:hook = PreSync
# caravan:hook-delete-policy = HookSucceeded
#
# Runs before every sync, for example to migrate a database schema.
job "hello-migrate" {
  type = "batch"

  group "migrate" {
    task "migrate" {
      driver = "docker"

      config {
        image   = "busybox:1.37"
        command = "sh"
        args    = ["-c", "echo 'Running migrations...' && sleep 2"]
      }

      resources {
        cpu    = 50
        memory = 32
      }
    }
  }
}
