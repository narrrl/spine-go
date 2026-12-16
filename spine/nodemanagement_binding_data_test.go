package spine

import (
	"testing"

	"github.com/enbility/spine-go/api"
	"github.com/enbility/spine-go/mocks"
	"github.com/enbility/spine-go/model"
	"github.com/enbility/spine-go/util"
	"github.com/stretchr/testify/assert"
)

// a notify or reply of nodeManagementBindingData carries the bindings of the
// remote device (SPINE Protocol Specification 7.3.3), it is no error
func TestNodemanagement_BindingDataNotifyAndReplyAccepted(t *testing.T) {
	localDevice, localEntity := createLocalDeviceAndEntity(1)
	remoteDevice := createRemoteDevice(localDevice, "ski", mocks.NewSenderInterface(t))
	localDevice.AddRemoteDeviceForSki(remoteDevice.ski, remoteDevice)
	_, remoteServer := createRemoteEntityAndFeature(remoteDevice, 1, model.FeatureTypeTypeLoadControl, "")
	localClient, _ := createLocalFeatures(localEntity, model.FeatureTypeTypeLoadControl, "")

	sut := localDevice.NodeManagement()

	for _, classifier := range []model.CmdClassifierType{model.CmdClassifierTypeNotify, model.CmdClassifierTypeReply} {
		msg := api.Message{
			Cmd: model.CmdType{
				Function: util.Ptr(model.FunctionTypeNodeManagementBindingData),
				NodeManagementBindingData: &model.NodeManagementBindingDataType{
					BindingEntry: []model.BindingManagementEntryDataType{
						{ClientAddress: localClient.Address(), ServerAddress: remoteServer.Address()},
					},
				},
			},
			CmdClassifier: classifier,
			RequestHeader: &model.HeaderType{},
			DeviceRemote:  remoteDevice,
			EntityRemote:  remoteServer.Entity(),
			FeatureRemote: remoteServer,
		}
		assert.Nil(t, sut.HandleMessage(&msg), classifier)
	}
}

// the same for nodeManagementSubscriptionData (SPINE Protocol Specification 7.4.3)
func TestNodemanagement_SubscriptionDataNotifyAndReplyAccepted(t *testing.T) {
	localDevice, localEntity := createLocalDeviceAndEntity(1)
	remoteDevice := createRemoteDevice(localDevice, "ski", mocks.NewSenderInterface(t))
	localDevice.AddRemoteDeviceForSki(remoteDevice.ski, remoteDevice)
	_, remoteServer := createRemoteEntityAndFeature(remoteDevice, 1, model.FeatureTypeTypeLoadControl, "")
	localClient, _ := createLocalFeatures(localEntity, model.FeatureTypeTypeLoadControl, "")

	sut := localDevice.NodeManagement()

	for _, classifier := range []model.CmdClassifierType{model.CmdClassifierTypeNotify, model.CmdClassifierTypeReply} {
		msg := api.Message{
			Cmd: model.CmdType{
				Function: util.Ptr(model.FunctionTypeNodeManagementSubscriptionData),
				NodeManagementSubscriptionData: &model.NodeManagementSubscriptionDataType{
					SubscriptionEntry: []model.SubscriptionManagementEntryDataType{
						{ClientAddress: localClient.Address(), ServerAddress: remoteServer.Address()},
					},
				},
			},
			CmdClassifier: classifier,
			RequestHeader: &model.HeaderType{},
			DeviceRemote:  remoteDevice,
			EntityRemote:  remoteServer.Entity(),
			FeatureRemote: remoteServer,
		}
		assert.Nil(t, sut.HandleMessage(&msg), classifier)
	}
}

// a server that tells its binding table without a binding of a local client
// feature has released it: the client removes it too, so the application
// learns of it (SPINE Protocol Specification 7.3.4: releasing a binding
// deletes the entry on both partners; 7.3.6)
func TestNodemanagement_BindingDataNotifyRemovesReleasedClientBinding(t *testing.T) {
	localDevice, localEntity := createLocalDeviceAndEntity(1)
	remoteDevice := createRemoteDevice(localDevice, "ski", mocks.NewSenderInterface(t))
	localDevice.AddRemoteDeviceForSki(remoteDevice.ski, remoteDevice)
	_, remoteServer := createRemoteEntityAndFeature(remoteDevice, 1, model.FeatureTypeTypeLoadControl, "")
	_, remoteServer2 := createRemoteEntityAndFeature(remoteDevice, 2, model.FeatureTypeTypeMeasurement, "")
	localClient, _ := createLocalFeatures(localEntity, model.FeatureTypeTypeLoadControl, "")
	localClient2, _ := createLocalFeatures(localEntity, model.FeatureTypeTypeMeasurement, "")

	bindingMgr := localDevice.BindingManager()
	assert.Nil(t, bindingMgr.AddBinding(remoteDevice, model.BindingManagementRequestCallType{
		ClientAddress: localClient.Address(), ServerAddress: remoteServer.Address(),
	}))
	assert.Nil(t, bindingMgr.AddBinding(remoteDevice, model.BindingManagementRequestCallType{
		ClientAddress: localClient2.Address(), ServerAddress: remoteServer2.Address(),
	}))

	notify := func(entries []model.BindingManagementEntryDataType, filter bool) {
		cmd := model.CmdType{
			Function:                  util.Ptr(model.FunctionTypeNodeManagementBindingData),
			NodeManagementBindingData: &model.NodeManagementBindingDataType{BindingEntry: entries},
		}
		msg := api.Message{
			Cmd:           cmd,
			CmdClassifier: model.CmdClassifierTypeNotify,
			RequestHeader: &model.HeaderType{},
			DeviceRemote:  remoteDevice,
			EntityRemote:  remoteServer.Entity(),
			FeatureRemote: remoteServer,
		}
		if filter {
			msg.FilterPartial = &model.FilterType{CmdControl: &model.CmdControlType{Partial: &model.ElementTagType{}}}
		}
		assert.Nil(t, localDevice.NodeManagement().HandleMessage(&msg))
	}

	// the server's own entries may leave out both device addresses
	entry2 := model.BindingManagementEntryDataType{
		ClientAddress: &model.FeatureAddressType{Entity: localClient2.Address().Entity, Feature: localClient2.Address().Feature},
		ServerAddress: &model.FeatureAddressType{Entity: remoteServer2.Address().Entity, Feature: remoteServer2.Address().Feature},
	}
	// a partial notify does not say what is gone
	notify([]model.BindingManagementEntryDataType{entry2}, true)
	assert.True(t, bindingMgr.HasBinding(localClient.Address(), remoteServer.Address()))

	notify([]model.BindingManagementEntryDataType{entry2}, false)
	assert.False(t, bindingMgr.HasBinding(localClient.Address(), remoteServer.Address()))
	assert.True(t, bindingMgr.HasBinding(localClient2.Address(), remoteServer2.Address()))

	notify(nil, false)
	assert.False(t, bindingMgr.HasBinding(localClient2.Address(), remoteServer2.Address()))
}
