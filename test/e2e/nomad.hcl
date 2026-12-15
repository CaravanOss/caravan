# Configuration of the disposable Nomad dev agent used by the end-to-end
# tests: nomad agent -dev -config test/e2e/nomad.hcl
plugin "raw_exec" {
  config {
    enabled = true
  }
}

# Skip the cloud fingerprinters: on CI runners, the AWS metadata lookup can
# time out and stop the agent from starting.
client {
  options = {
    "fingerprint.denylist" = "env_aws,env_azure,env_gce,env_digitalocean"
  }
}
