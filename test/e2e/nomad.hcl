# Configuration of the disposable Nomad dev agent used by the end-to-end
# tests: nomad agent -dev -config test/e2e/nomad.hcl
plugin "raw_exec" {
  config {
    enabled = true
  }
}
