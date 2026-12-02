# ACL policy for the token Ward uses to manage Nomad.
#
#   nomad acl policy apply -description "Ward GitOps agent" ward deploy/nomad/ward.policy.hcl
#   nomad acl token create -name ward -policy ward
#
# Give Ward the Secret ID of the token. Replace "*" with the namespaces Ward
# deploys to, to limit it to them. The variables rule must cover the state
# namespace (default unless state_namespace is set).
#
# Creating namespaces (create_namespace) needs a management token: create
# them yourself instead.

namespace "*" {
  # Read, plan, register and stop jobs; follow their allocations and deployments.
  capabilities = ["list-jobs", "parse-job", "read-job", "submit-job"]

  # Ward records which jobs belong to which application under ward/.
  variables {
    path "ward/*" {
      capabilities = ["list", "read", "write", "destroy"]
    }
  }
}

# The cluster page: client nodes and the agent's version.
node {
  policy = "read"
}

agent {
  policy = "read"
}
