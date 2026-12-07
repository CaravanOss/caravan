cluster "local" {
  address = "http://127.0.0.1:5646"   # ou 4646 pour ton Nomad système
}

application "hello" {
  source {
    repo      = "file:///home/moussa/projects/nomad-gitops"
    revision  = "feat/agent-core"
    path      = "examples/apps/hello"
    var_files = ["envs/dev.vars.hcl"]
  }
  destination {
    namespace = "hello"
  }
  sync_policy {
    create_namespace = true
  }
}