package spine

import (
	"fmt"
	"reflect"

	"github.com/enbility/spine-go/api"
	"github.com/enbility/spine-go/model"
	"github.com/enbility/spine-go/util"
)

func NewNodeManagementBindingRequestCallType(clientAddress *model.FeatureAddressType, serverAddress *model.FeatureAddressType, featureType model.FeatureTypeType) *model.NodeManagementBindingRequestCallType {
	return &model.NodeManagementBindingRequestCallType{
		BindingRequest: &model.BindingManagementRequestCallType{
			ClientAddress:     clientAddress,
			ServerAddress:     serverAddress,
			ServerFeatureType: &featureType,
		},
	}
}

func NewNodeManagementBindingDeleteCallType(clientAddress *model.FeatureAddressType, serverAddress *model.FeatureAddressType) *model.NodeManagementBindingDeleteCallType {
	return &model.NodeManagementBindingDeleteCallType{
		BindingDelete: &model.BindingManagementDeleteCallType{
			ClientAddress: clientAddress,
			ServerAddress: serverAddress,
		},
	}
}

// route bindings request calls to the appropriate feature implementation and add the bindings to the current list
func (r *NodeManagement) processReadBindingData(message *api.Message) error {
	bindingMgr := r.Device().BindingManager()
	remoteDeviceBindingEntries := bindingMgr.BindingsForRemoteDevice(message.FeatureRemote.Device())

	cmd := model.CmdType{
		NodeManagementBindingData: &model.NodeManagementBindingDataType{
			BindingEntry: remoteDeviceBindingEntries,
		},
	}

	return message.DeviceRemote.Sender().Reply(message.RequestHeader, r.Address(), cmd)
}

// a reply or notify of nodeManagementBindingData holds the binding entries
// of the remote device that concern the local device (SPINE Protocol
// Specification 7.3.3): keep them on the remote NodeManagement and drop
// the bindings of local client features the remote server no longer lists
func (r *NodeManagement) processReplyBindingData(message *api.Message, data *model.NodeManagementBindingDataType) error {
	if message.FeatureRemote != nil {
		_, _ = message.FeatureRemote.UpdateData(true, model.FunctionTypeNodeManagementBindingData, data, message.FilterPartial, message.FilterDelete)
	}

	// only a full list says which bindings are gone
	if message.FilterPartial == nil && message.FilterDelete == nil {
		r.removeBindingsReleasedByRemoteServer(message.DeviceRemote, data)
	}

	payload := api.EventPayload{
		Ski:           message.DeviceRemote.Ski(),
		EventType:     api.EventTypeDataChange,
		ChangeType:    api.ElementChangeUpdate,
		Feature:       message.FeatureRemote,
		Device:        message.DeviceRemote,
		Entity:        message.EntityRemote,
		Function:      model.FunctionTypeNodeManagementBindingData,
		CmdClassifier: util.Ptr(message.CmdClassifier),
		Data:          data,
	}
	r.Device().Events().Publish(payload)

	return nil
}

// removes the bindings of local client features to server features of the
// remote device that are not in the binding entries the remote device sent:
// either partner may release a binding, and releasing it deletes the entry
// on both (SPINE Protocol Specification 7.3.1 rule 6, 7.3.4, 7.3.6)
func (r *NodeManagement) removeBindingsReleasedByRemoteServer(remoteDevice api.DeviceRemoteInterface, data *model.NodeManagementBindingDataType) {
	if remoteDevice == nil || remoteDevice.Address() == nil {
		return
	}

	var entries []model.BindingManagementEntryDataType
	if data != nil {
		entries = data.BindingEntry
	}

	localAddress := r.Device().Address()
	remoteAddress := remoteDevice.Address()

	bindingMgr := r.Device().BindingManager()
	for _, binding := range bindingMgr.BindingsForRemoteDevice(remoteDevice) {
		if binding.ClientAddress == nil || binding.ServerAddress == nil ||
			!reflect.DeepEqual(binding.ClientAddress.Device, localAddress) ||
			!reflect.DeepEqual(binding.ServerAddress.Device, remoteAddress) {
			continue
		}

		listed := false
		for _, entry := range entries {
			client, server := bindingEntryAddresses(entry, localAddress, remoteAddress)
			if reflect.DeepEqual(client, binding.ClientAddress) && reflect.DeepEqual(server, binding.ServerAddress) {
				listed = true
				break
			}
		}
		if listed {
			continue
		}

		_ = bindingMgr.RemoveBinding(remoteDevice, model.BindingManagementDeleteCallType{
			ClientAddress: binding.ClientAddress,
			ServerAddress: binding.ServerAddress,
		})
	}
}

// returns the addresses of a received binding entry with absent device
// address parts filled in according to SPINE Protocol Specification 7.3.3:
// both absent means a server feature of the sender and a client feature of
// the recipient, one absent is the recipient's
func bindingEntryAddresses(entry model.BindingManagementEntryDataType, recipient, sender *model.AddressDeviceType) (*model.FeatureAddressType, *model.FeatureAddressType) {
	if entry.ClientAddress == nil || entry.ServerAddress == nil {
		return nil, nil
	}

	client := *entry.ClientAddress
	server := *entry.ServerAddress

	switch {
	case client.Device == nil && server.Device == nil:
		client.Device = recipient
		server.Device = sender
	case client.Device == nil:
		client.Device = recipient
	case server.Device == nil:
		server.Device = recipient
	}

	return &client, &server
}

func (r *NodeManagement) handleMsgBindingData(message *api.Message, data *model.NodeManagementBindingDataType) error {
	switch message.CmdClassifier {
	case model.CmdClassifierTypeRead:
		return r.processReadBindingData(message)

	case model.CmdClassifierTypeReply, model.CmdClassifierTypeNotify:
		return r.processReplyBindingData(message, data)

	default:
		return fmt.Errorf("nodemanagement.handleBindingData: NodeManagementBindingData CmdClassifierType not implemented: %s", message.CmdClassifier)
	}
}

func (r *NodeManagement) handleMsgBindingRequestCall(message *api.Message, data *model.NodeManagementBindingRequestCallType) error {
	switch message.CmdClassifier {
	case model.CmdClassifierTypeCall:
		bindingMgr := r.Device().BindingManager()

		createData := r.createBindingAddMissingDeviceAddresses(message, data.BindingRequest)

		return bindingMgr.AddBinding(message.FeatureRemote.Device(), *createData)

	default:
		return fmt.Errorf("nodemanagement.handleBindingRequestCall: NodeManagementBindingRequestCall CmdClassifierType not implemented: %s", message.CmdClassifier)
	}
}

func (r *NodeManagement) handleMsgBindingDeleteCall(message *api.Message, data *model.NodeManagementBindingDeleteCallType) error {
	switch message.CmdClassifier {
	case model.CmdClassifierTypeCall:
		bindingMgr := r.Device().BindingManager()

		deleteData := r.deleteBindingAddMissingDeviceAddresses(message, data.BindingDelete)

		return bindingMgr.RemoveBinding(message.FeatureRemote.Device(), *deleteData)

	default:
		return fmt.Errorf("nodemanagement.handleBindingDeleteCall: NodeManagementBindingRequestCall CmdClassifierType not implemented: %s", message.CmdClassifier)
	}
}

// adds potentially missing device addresses to the binding data according to SPINE protocol spec 7.3.2
func (r *NodeManagement) createBindingAddMissingDeviceAddresses(message *api.Message, data *model.BindingManagementRequestCallType) *model.BindingManagementRequestCallType {
	// any device address missing rule according to the spec:
	// If absent, the receiver has to identify the device via some other method.

	// subscriptions can only be requested by clients, so the server must be the recipient
	if data.ClientAddress.Device == nil {
		data.ClientAddress.Device = message.DeviceRemote.Address()
	}
	if data.ServerAddress.Device == nil {
		data.ServerAddress.Device = r.Device().Address()
	}

	return data
}

// adds potentially missing device addresses to the binding data according to SPINE protocol spec 7.3.4
func (r *NodeManagement) deleteBindingAddMissingDeviceAddresses(message *api.Message, data *model.BindingManagementDeleteCallType) *model.BindingManagementDeleteCallType {
	if data.ClientAddress.Device == nil && data.ServerAddress.Device == nil {
		// if both are missing, then client has to be the recipient, and server the sender
		data.ClientAddress.Device = r.Device().Address()
		data.ServerAddress.Device = message.DeviceRemote.Address()
	} else if data.ClientAddress.Device == nil {
		// only the recipient address may be missing
		data.ClientAddress.Device = r.Device().Address()
	} else if data.ServerAddress.Device == nil {
		// only the recipient address may be missing
		data.ServerAddress.Device = r.Device().Address()
	}

	return data
}
