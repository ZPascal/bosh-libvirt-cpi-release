package vm

import (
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

	newContents, err := vm.configureAgent(agentEnv)
	if err != nil {
		return err
	}

	return vm.writeSettingsISO(newContents)
}

// writeSettingsISO writes the agent env to the VM's settings ISO.
func (vm VMImpl) writeSettingsISO(env []byte) error {
	if vm.completeSettings != nil {
		env = vm.completeSettings(env)
	}

	isoBytes, err := ISO9660{FileName: "ENV", Contents: env}.Bytes()
	if err != nil {
		return bosherr.WrapError(err, "Marshaling agent env to ISO")
	}

	err = vm.store.Put(settingsISOName, isoBytes)
	if err != nil {
		return bosherr.WrapError(err, "Updating agent env")
	}

	return nil
}
