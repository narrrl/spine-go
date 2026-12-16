package spine

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sync"

	"github.com/enbility/ship-go/logging"
	"github.com/enbility/spine-go/api"
	"github.com/enbility/spine-go/model"
	"github.com/enbility/spine-go/util"
)

type BindingManager struct {
	localDevice api.DeviceLocalInterface

	// serializes changes of the binding table, so a decision of the policy
	// holds until the binding is added
	mux    sync.Mutex
	policy api.BindingPolicy
}

func NewBindingManager(localDevice api.DeviceLocalInterface) *BindingManager {
	c := &BindingManager{
		localDevice: localDevice,
	}

	return c
}

// Add a binding between a client and server feature where one of each is local and the other one is remote
//
// Note: The device values of both addresses may not be nil
func (c *BindingManager) AddBinding(remoteDevice api.DeviceRemoteInterface, data model.BindingManagementRequestCallType) error {
	// binding already exists, we're already in the desired state
	// return success to indicate that the binding exists and simplify synchronization between local and remote device
	if c.HasBinding(data.ClientAddress, data.ServerAddress) {
		return nil
	}

	localFeature, remoteFeature, localRole, remoteRole, err := addressDetails(c.localDevice, remoteDevice, data.ClientAddress, data.ServerAddress)
	if err != nil {
		return err
	}

	// TC_SPINE_BIND_001 / [SPINE-TS-BIND-01]: a binding request targeting the
	// local primary NodeManagement feature (entity 0 / feature 0) must be
	// rejected. NodeManagement uses RoleTypeSpecial; only reject when it is the
	// local server (i.e. the binding target).
	if localRole == model.RoleTypeServer && localFeature.Type() == model.FeatureTypeTypeNodeManagement {
		return errors.New("bindings to the NodeManagement feature are not allowed")
	}

	// the server feature type is optional, only validate it if it is set
	if data.ServerFeatureType != nil {
		if err := c.checkRoleAndType(localFeature, localRole, *data.ServerFeatureType); err != nil {
			return err
		}
		if err := c.checkRoleAndType(remoteFeature, remoteRole, *data.ServerFeatureType); err != nil {
			return err
		}
	}

	c.mux.Lock()

	// a request handled in the meantime may have added it
	if c.HasBinding(data.ClientAddress, data.ServerAddress) {
		c.mux.Unlock()
		return nil
	}

	var payloads []api.EventPayload
	if localRole == model.RoleTypeServer {
		var err error
		if payloads, err = c.decide(remoteDevice, localFeature, remoteFeature, data); err != nil {
			c.mux.Unlock()
			return err
		}
	}

	bindingEntry := model.BindingManagementEntryDataType{
		ClientAddress: data.ClientAddress,
		ServerAddress: data.ServerAddress,
	}

	nodeMgmt := c.localDevice.NodeManagement()
	bindingData := c.bindingData()
	bindingData.BindingEntry = append(bindingData.BindingEntry, bindingEntry)

	nodeMgmt.SetData(model.FunctionTypeNodeManagementBindingData, bindingData)

	c.mux.Unlock()

	payloads = append(payloads, api.EventPayload{
		Ski:          remoteDevice.Ski(),
		EventType:    api.EventTypeBindingChange,
		ChangeType:   api.ElementChangeAdd,
		Data:         data,
		Device:       remoteDevice,
		Entity:       remoteFeature.Entity(),
		Feature:      remoteFeature,
		LocalFeature: localFeature,
	})
	c.publish(payloads)

	return nil
}

// Set the policy that decides on every binding to a local server feature.
// Without a policy (nil) a server feature permits a single binding.
func (c *BindingManager) SetBindingPolicy(policy api.BindingPolicy) {
	c.mux.Lock()
	defer c.mux.Unlock()

	c.policy = policy
}

// decides on a binding to the local server feature, and removes the
// existing bindings of the feature if the policy says so; returns the events
// of the removed bindings
//
// expects c.mux to be locked
func (c *BindingManager) decide(
	remoteDevice api.DeviceRemoteInterface,
	localFeature api.FeatureLocalInterface,
	remoteFeature api.FeatureRemoteInterface,
	data model.BindingManagementRequestCallType) ([]api.EventPayload, error) {
	existing := c.BindingsForFeatureAddress(*localFeature.Address())

	if c.policy == nil {
		// a local feature can only have one remote binding by default
		// see also https://github.com/enbility/spine-go/issues/25
		if len(existing) > 0 {
			return nil, errors.New("the server feature already has a binding")
		}
		return nil, nil
	}

	decision, errType := c.policy(api.BindingRequest{
		RemoteDevice:  remoteDevice,
		ServerFeature: localFeature,
		ClientFeature: remoteFeature,
		ClientAddress: data.ClientAddress,
		ServerAddress: data.ServerAddress,
		Existing:      existing,
	})

	switch decision {
	case api.BindingDecisionAccept:
		return nil, nil

	case api.BindingDecisionReplace:
		var payloads []api.EventPayload
		for _, binding := range existing {
			if binding.ClientAddress == nil || binding.ClientAddress.Device == nil {
				continue
			}
			bindingDevice := c.localDevice.RemoteDeviceForAddress(*binding.ClientAddress.Device)
			payloads = append(payloads, c.removeBinding(bindingDevice, model.BindingManagementDeleteCallType{
				ClientAddress: binding.ClientAddress,
				ServerAddress: binding.ServerAddress,
			})...)
		}
		return payloads, nil

	default:
		if errType == nil {
			// SPINE Protocol Specification 7.3.2: a declined binding request
			// is answered with errorNumber 7
			errType = model.NewErrorType(model.ErrorNumberTypeCommandRejected, "binding request refused")
		}
		return nil, &api.BindingRefusedError{Err: errType}
	}
}

// publishes the events of changed bindings and tells the remote devices
// concerned their binding entries
func (c *BindingManager) publish(payloads []api.EventPayload) {
	for _, payload := range payloads {
		c.localDevice.Events().Publish(payload)
	}

	var notified []string
	for _, payload := range payloads {
		if payload.Device == nil || slices.Contains(notified, payload.Device.Ski()) {
			continue
		}
		notified = append(notified, payload.Device.Ski())
		c.notifyBindingData(payload.Device)
	}
}

// sends the binding entries that concern a remote device to it, if it
// subscribed to the local NodeManagement: subscribers are notified of
// changes of the server's data (SPINE Protocol Specification 7.4.1), and
// binding entries are only exchanged between the two devices they concern
// (7.3.3), so each subscriber gets its own entries as a full list
func (c *BindingManager) notifyBindingData(remoteDevice api.DeviceRemoteInterface) {
	remoteAddress := remoteDevice.Address()
	sender := remoteDevice.Sender()
	if remoteAddress == nil || sender == nil {
		return
	}

	nodeMgmt := c.localDevice.NodeManagement()
	subscriptions := c.localDevice.SubscriptionManager().SubscriptionsForFeatureAddress(*nodeMgmt.Address())

	var cmd *model.CmdType
	for _, subscription := range subscriptions {
		if subscription.ClientAddress == nil || subscription.ClientAddress.Device == nil ||
			*subscription.ClientAddress.Device != *remoteAddress ||
			!reflect.DeepEqual(subscription.ServerAddress, nodeMgmt.Address()) {
			continue
		}

		if cmd == nil {
			cmd = &model.CmdType{
				Function: util.Ptr(model.FunctionTypeNodeManagementBindingData),
				NodeManagementBindingData: &model.NodeManagementBindingDataType{
					BindingEntry: c.BindingsForRemoteDevice(remoteDevice),
				},
			}
		}

		_, _ = sender.Notify(subscription.ServerAddress, subscription.ClientAddress, *cmd)
	}
}

// Remove a binding between a client and server feature where one of each is local and the other one is remote
//
// Note: The device values of both addresses may not be nil
func (c *BindingManager) RemoveBinding(remoteDevice api.DeviceRemoteInterface, data model.BindingManagementDeleteCallType) error {
	c.mux.Lock()
	payloads := c.removeBinding(remoteDevice, data)
	c.mux.Unlock()

	c.publish(payloads)

	return nil
}

// removes the bindings matching data and returns the events to publish
//
// expects c.mux to be locked
func (c *BindingManager) removeBinding(remoteDevice api.DeviceRemoteInterface, data model.BindingManagementDeleteCallType) []api.EventPayload {
	bindingData := c.bindingData()

	newBindingData := &model.NodeManagementBindingDataType{
		BindingEntry: []model.BindingManagementEntryDataType{},
	}
	deletedBindings := []model.BindingManagementEntryDataType{}

	for _, item := range bindingData.BindingEntry {
		// remove a specific binding
		if data.ClientAddress.Feature != nil &&
			reflect.DeepEqual(item.ClientAddress, data.ClientAddress) &&
			reflect.DeepEqual(item.ServerAddress, data.ServerAddress) {
			deletedBindings = append(deletedBindings, item)
			continue
		}

		// remove all bindings for a specific entity with the same "role-relation"
		if data.ClientAddress.Feature == nil &&
			data.ClientAddress.Entity != nil &&
			reflect.DeepEqual(item.ClientAddress.Device, data.ClientAddress.Device) &&
			reflect.DeepEqual(item.ServerAddress.Device, data.ServerAddress.Device) &&
			reflect.DeepEqual(item.ClientAddress.Entity, data.ClientAddress.Entity) &&
			reflect.DeepEqual(item.ServerAddress.Entity, data.ServerAddress.Entity) {
			deletedBindings = append(deletedBindings, item)
			continue
		}

		// remove all bindings for a specific device with the same "role-relation"
		if data.ClientAddress.Feature == nil &&
			data.ClientAddress.Entity == nil &&
			reflect.DeepEqual(item.ClientAddress.Device, data.ClientAddress.Device) &&
			reflect.DeepEqual(item.ServerAddress.Device, data.ServerAddress.Device) {
			deletedBindings = append(deletedBindings, item)
			continue
		}

		newBindingData.BindingEntry = append(newBindingData.BindingEntry, item)
	}

	// we did not find any binding to delete, so we're already in the desired state
	// return success to indicate that the binding doesn't exist and simplify synchronization between local and remote device
	if len(deletedBindings) == 0 {
		return nil
	}

	nodeMgmt := c.localDevice.NodeManagement()

	nodeMgmt.SetData(model.FunctionTypeNodeManagementBindingData, newBindingData)

	if remoteDevice == nil {
		return nil
	}

	var payloads []api.EventPayload
	for _, item := range deletedBindings {
		// inform about every deleted binding
		if localFeature, remoteFeature, _, _, err := addressDetails(c.localDevice, remoteDevice, item.ClientAddress, item.ServerAddress); err == nil {
			payloads = append(payloads, api.EventPayload{
				Ski:          remoteDevice.Ski(),
				EventType:    api.EventTypeBindingChange,
				ChangeType:   api.ElementChangeRemove,
				Data:         data,
				Device:       remoteDevice,
				Entity:       remoteFeature.Entity(),
				Feature:      remoteFeature,
				LocalFeature: localFeature,
			})
		}
	}

	return payloads
}

// Remove all stored bindings for a given remote device
func (c *BindingManager) RemoveBindingsForRemoteDevice(remoteDevice api.DeviceRemoteInterface) {
	if remoteDevice == nil {
		return
	}

	for _, entity := range remoteDevice.Entities() {
		c.RemoveBindingsForRemoteEntity(entity)
	}
}

// Remove all stored bindings for a given remote device entity
func (c *BindingManager) RemoveBindingsForRemoteEntity(remoteEntity api.EntityRemoteInterface) {
	if remoteEntity == nil {
		return
	}

	bindingData := c.bindingData()

	remoteDeviceAddress := remoteEntity.Device().Address()
	remoteEntityAddress := remoteEntity.Address().Entity

	for _, binding := range bindingData.BindingEntry {
		// check if binding matches ClientAddress or ServerAddress
		if !isMatchingClientOrServerByDeviceAndEntity(
			binding.ClientAddress, binding.ServerAddress,
			remoteDeviceAddress, remoteEntityAddress) {
			continue
		}

		_ = c.RemoveBinding(remoteEntity.Device(), model.BindingManagementDeleteCallType{
			ClientAddress: binding.ClientAddress,
			ServerAddress: binding.ServerAddress,
		})
	}
}

// Remove all stored bindings for a given local device entity
func (c *BindingManager) RemoveBindingsForLocalEntity(localEntity api.EntityLocalInterface) {
	if localEntity == nil {
		return
	}

	bindingData := c.bindingData()

	localDeviceAddress := localEntity.Device().Address()
	localEntityAddress := localEntity.Address().Entity

	for _, binding := range bindingData.BindingEntry {
		// check if binding matches ClientAddress or ServerAddress
		if !isMatchingClientOrServerByDeviceAndEntity(
			binding.ClientAddress, binding.ServerAddress,
			localDeviceAddress, localEntityAddress) {
			continue
		}

		var remoteDevice api.DeviceRemoteInterface

		if reflect.DeepEqual(binding.ClientAddress.Device, localDeviceAddress) {
			// defense in depth in case invalid bindings are ever added
			if binding.ServerAddress == nil || binding.ServerAddress.Device == nil {
				logging.Log().Debug("skipping invalid binding with unset ServerAddress")
				continue
			}
			remoteDevice = c.localDevice.RemoteDeviceForAddress(*binding.ServerAddress.Device)
		} else {
			// defense in depth in case invalid bindings are ever added
			if binding.ClientAddress == nil || binding.ClientAddress.Device == nil {
				logging.Log().Debug("skipping invalid binding with unset ClientAddress")
				continue
			}
			remoteDevice = c.localDevice.RemoteDeviceForAddress(*binding.ClientAddress.Device)
		}

		_ = c.RemoveBinding(remoteDevice, model.BindingManagementDeleteCallType{
			ClientAddress: binding.ClientAddress,
			ServerAddress: binding.ServerAddress,
		})
	}
}

// Checks if a binding between the client and server feature exists
func (c *BindingManager) HasBinding(clientAddress, serverAddress *model.FeatureAddressType) bool {
	bindingData := c.bindingData()

	for _, item := range bindingData.BindingEntry {
		if reflect.DeepEqual(item.ClientAddress, clientAddress) &&
			reflect.DeepEqual(item.ServerAddress, serverAddress) {
			return true
		}
	}

	return false
}

// Return all stored bindings for a given remote device
func (c *BindingManager) BindingsForRemoteDevice(remoteDevice api.DeviceRemoteInterface) []model.BindingManagementEntryDataType {
	bindingData := c.bindingData()

	filteredBindings := []model.BindingManagementEntryDataType{}

	if bindingData != nil {
		for _, binding := range bindingData.BindingEntry {
			if reflect.DeepEqual(binding.ClientAddress.Device, remoteDevice.Address()) ||
				reflect.DeepEqual(binding.ServerAddress.Device, remoteDevice.Address()) {
				filteredBindings = append(filteredBindings, binding)
			}
		}
	}

	return filteredBindings
}

// Return all stored bindings for a given feature address
func (c *BindingManager) BindingsForFeatureAddress(featureAddress model.FeatureAddressType) []model.BindingManagementEntryDataType {
	bindingData := c.bindingData()

	filteredBindings := []model.BindingManagementEntryDataType{}

	if bindingData != nil {
		for _, binding := range bindingData.BindingEntry {
			if reflect.DeepEqual(*binding.ClientAddress, featureAddress) ||
				reflect.DeepEqual(*binding.ServerAddress, featureAddress) {
				filteredBindings = append(filteredBindings, binding)
			}
		}
	}

	return filteredBindings
}

func (c *BindingManager) bindingData() *model.NodeManagementBindingDataType {
	nodeMgmt := c.localDevice.NodeManagement()
	bindingDataCopy := nodeMgmt.DataCopy(model.FunctionTypeNodeManagementBindingData)
	return bindingDataCopy.(*model.NodeManagementBindingDataType)
}

func (c *BindingManager) checkRoleAndType(feature api.FeatureInterface, role model.RoleType, featureType model.FeatureTypeType) error {
	if feature.Role() != model.RoleTypeSpecial && feature.Role() != role {
		return fmt.Errorf("found feature %s is not matching required role %s", feature.Type(), role)
	}

	if feature.Type() != featureType && feature.Type() != model.FeatureTypeTypeGeneric {
		return fmt.Errorf("found feature %s is not matching required type %s", feature.Type(), featureType)
	}

	return nil
}
