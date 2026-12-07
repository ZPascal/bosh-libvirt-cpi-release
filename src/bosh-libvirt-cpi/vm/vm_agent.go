package vm

import (
	"encoding/json"

	apiv1 "github.com/cloudfoundry/bosh-cpi-go/apiv1"
	bosherr "github.com/cloudfoundry/bosh-utils/errors"
)

// ConfigureAgent writes the agent env to the VM's store.
func (vm VMImpl) ConfigureAgent(agentEnv apiv1.AgentEnv) error {
	_, err := vm.configureAgent(agentEnv)
	return err
}

func (vm VMImpl) configureAgent(agentEnv apiv1.AgentEnv) ([]byte, error) {
	bytes, err := agentEnv.AsBytes()
	if err != nil {
		return nil, bosherr.WrapError(err, "Marshalling agent env")
	}

	err = vm.store.Put("env.json", bytes)
	if err != nil {
		return nil, bosherr.WrapError(err, "Updating agent env")
	}

	return bytes, nil
}

func (vm VMImpl) reconfigureAgent(agentEnvFunc func(apiv1.AgentEnv)) error {
	prevContents, err := vm.store.Get("env.json")
	if err != nil {
		return bosherr.WrapError(err, "Fetching agent env")
	}

	agentEnv, err := apiv1.NewAgentEnvFactory().FromBytes(prevContents)
	if err != nil {
		return bosherr.WrapError(err, "Unmarshalling agent env")
	}

	agentEnvFunc(agentEnv)

	newContents, err := agentEnv.AsBytes()
	if err != nil {
		return bosherr.WrapError(err, "Marshalling agent env")
	}

	// Keep top-level keys that apiv1.AgentEnv does not model (e.g. the local
	// blobstore injected for VBox config drives), otherwise they would be
	// dropped from env.json/env.iso on every disk attach/detach.
	newContents = preserveUnknownAgentEnvKeys(prevContents, newContents)

	err = vm.store.Put("env.json", newContents)
	if err != nil {
		return bosherr.WrapError(err, "Updating agent env")
	}

	isoBytes, err := ISO9660{FileName: "ENV", Contents: newContents}.Bytes()
	if err != nil {
		return bosherr.WrapError(err, "Marshaling agent env to ISO")
	}

	err = vm.store.Put("env.iso", isoBytes)
	if err != nil {
		return bosherr.WrapError(err, "Updating agent env")
	}

	return nil
}

// preserveUnknownAgentEnvKeys copies top-level keys present in prev but absent
// from next into next. On any JSON error next is returned unchanged.
func preserveUnknownAgentEnvKeys(prev, next []byte) []byte {
	var prevMap, nextMap map[string]json.RawMessage
	if err := json.Unmarshal(prev, &prevMap); err != nil {
		return next
	}
	if err := json.Unmarshal(next, &nextMap); err != nil {
		return next
	}
	changed := false
	for k, v := range prevMap {
		if _, ok := nextMap[k]; !ok {
			nextMap[k] = v
			changed = true
		}
	}
	if !changed {
		return next
	}
	merged, err := json.Marshal(nextMap)
	if err != nil {
		return next
	}
	return merged
}
