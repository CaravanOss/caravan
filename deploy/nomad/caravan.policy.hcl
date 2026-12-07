# ACL policy for the token Caravan uses to manage Nomad.
#
#   nomad acl policy apply -description "Caravan GitOps agent" caravan deploy/nomad/caravan.policy.hcl
#   nomad acl token create -name caravan -policy caravan
#
# Give Caravan the Secret ID of the token. Replace "*" with the namespaces Caravan
# deploys to, to limit it to them. The variables rule must cover the state
# namespace (default unless state_namespace is set).
#
# Creating namespaces (create_namespace) needs a management token: create
# them yourself instead.

namespace "*" {
  # Read, plan, register and stop jobs; follow their allocations and
  # deployments; read their logs on the job pages.
  # Add "alloc-exec" to use the console (it must also be turned on in Caravan).
  capabilities = ["list-jobs", "parse-job", "read-job", "submit-job", "read-logs"]

  # Caravan records which jobs belong to which application under caravan/.
  variables {
    path "caravan/*" {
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
