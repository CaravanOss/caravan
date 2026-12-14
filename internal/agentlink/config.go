package agentlink

import (
	"os"
	"path/filepath"

	"google.golang.org/protobuf/proto"

	v1 "github.com/CaravanOss/caravan/gen/caravan/v1"
)

// configFile keeps the last configuration applied. It holds repository
// credentials: only the agent's user can read it.
const configFile = "config.pb"

// applyCached applies the configuration kept from the last connection.
func (c *Client) applyCached() {
	if c.Apply == nil {
		return
	}
	raw, err := os.ReadFile(filepath.Join(c.DataDir, dirName, configFile))
	if os.IsNotExist(err) {
		c.Logger.Info("no applications yet: waiting for the control plane")
		return
	}
	snap := &v1.ConfigSnapshot{}
	if err == nil {
		err = proto.Unmarshal(raw, snap)
	}
	if err == nil {
		err = c.Apply(snap)
	}
	if err != nil {
		c.Logger.Warn("cannot apply the configuration kept from the control plane", "error", err)
		return
	}
	c.applied = snap.Version
	c.Logger.Info("deploying the configuration kept from the control plane", "version", snap.Version, "applications", len(snap.Applications))
}

// applyConfig applies a configuration from the control plane and keeps it.
func (c *Client) applyConfig(snap *v1.ConfigSnapshot) *v1.ConfigApplied {
	res := &v1.ConfigApplied{Version: snap.Version}
	if c.Apply == nil {
		res.Error = "this agent cannot take its applications from the control plane"
		return res
	}
	if snap.Version == c.applied {
		return res // Sent again on reconnection.
	}
	if err := c.Apply(snap); err != nil {
		c.Logger.Warn("refused the configuration of the control plane", "version", snap.Version, "error", err)
		res.Error = err.Error()
		return res
	}
	c.applied = snap.Version
	raw, err := proto.Marshal(snap)
	if err == nil {
		err = writeFile(filepath.Join(c.DataDir, dirName, configFile), raw)
	}
	if err != nil {
		c.Logger.Warn("cannot keep the configuration of the control plane", "error", err)
	}
	c.Logger.Info("configuration from the control plane applied", "version", snap.Version, "applications", len(snap.Applications))
	return res
}
