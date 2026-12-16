package spine

import (
	"testing"

	"github.com/enbility/spine-go/api"
	"github.com/enbility/spine-go/mocks"
	"github.com/enbility/spine-go/model"
	"github.com/enbility/spine-go/util"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
)

type notifiedBindings struct {
	sender *mocks.SenderInterface
	got    [][]model.BindingManagementEntryDataType
}

// a remote device subscribed to the local NodeManagement, whose notifies of
// nodeManagementBindingData are recorded
func subscribedRemote(t *testing.T, localDevice *DeviceLocal, ski string) (*DeviceRemote, api.FeatureRemoteInterface, *notifiedBindings) {
	notified := &notifiedBindings{sender: mocks.NewSenderInterface(t)}
	remote := createRemoteDevice(localDevice, ski, notified.sender)
	client, _ := createRemoteEntityAndFeature(remote, 1, model.FeatureTypeTypeLoadControl, "")

	nodeMgmtEntity := NewEntityRemote(remote, model.EntityTypeTypeDeviceInformation, []model.AddressEntityType{0})
	remote.AddEntity(nodeMgmtEntity)
	nodeMgmt := NewFeatureRemote(0, nodeMgmtEntity, model.FeatureTypeTypeNodeManagement, model.RoleTypeSpecial)
	nodeMgmtEntity.AddFeature(nodeMgmt)
	localDevice.AddRemoteDeviceForSki(ski, remote)

	assert.Nil(t, localDevice.SubscriptionManager().AddSubscription(remote, model.SubscriptionManagementRequestCallType{
		ClientAddress: nodeMgmt.Address(),
		ServerAddress: localDevice.NodeManagement().Address(),
	}))

	notified.sender.On("Notify", mock.Anything, mock.Anything, mock.Anything).Run(func(args mock.Arguments) {
		assert.Equal(t, localDevice.NodeManagement().Address(), args.Get(0))
		assert.Equal(t, nodeMgmt.Address(), args.Get(1))
		cmd := args.Get(2).(model.CmdType)
		if assert.NotNil(t, cmd.NodeManagementBindingData) {
			assert.Equal(t, model.FunctionTypeNodeManagementBindingData, *cmd.Function)
			notified.got = append(notified.got, cmd.NodeManagementBindingData.BindingEntry)
		}
	}).Return(util.Ptr(model.MsgCounterType(1)), nil).Maybe()

	return remote, client, notified
}

// a subscriber of the NodeManagement learns of the changes of the binding
// entries that concern it (SPINE Protocol Specification 7.4.1, 7.3.3)
func TestBindingManager_NotifiesBindingTableChanges(t *testing.T) {
	localDevice, localEntity := createLocalDeviceAndEntity(1)
	_, server := createLocalFeatures(localEntity, model.FeatureTypeTypeLoadControl, "")

	preferred, preferredLC, preferredNotified := subscribedRemote(t, localDevice, "preferred")
	other, otherLC, otherNotified := subscribedRemote(t, localDevice, "other")

	// a remote device that did not subscribe is not notified
	quietSender := mocks.NewSenderInterface(t)
	quiet := createRemoteDevice(localDevice, "quiet", quietSender)
	quietLC, _ := createRemoteEntityAndFeature(quiet, 1, model.FeatureTypeTypeMeasurement, "")
	_, quietServer := createLocalFeatures(localEntity, model.FeatureTypeTypeMeasurement, "")
	localDevice.AddRemoteDeviceForSki("quiet", quiet)

	bindingMgr := localDevice.BindingManager()
	bindingMgr.SetBindingPolicy(func(request api.BindingRequest) (api.BindingDecision, *model.ErrorType) {
		if request.RemoteDevice.Ski() == preferred.Ski() {
			return api.BindingDecisionReplace, nil
		}
		return api.BindingDecisionAccept, nil
	})

	otherEntry := model.BindingManagementEntryDataType{ClientAddress: otherLC.Address(), ServerAddress: server.Address()}
	preferredEntry := model.BindingManagementEntryDataType{ClientAddress: preferredLC.Address(), ServerAddress: server.Address()}

	assert.Nil(t, bindingMgr.AddBinding(other, model.BindingManagementRequestCallType{
		ClientAddress: otherLC.Address(), ServerAddress: server.Address(),
	}))
	assert.Equal(t, [][]model.BindingManagementEntryDataType{{otherEntry}}, otherNotified.got)
	assert.Empty(t, preferredNotified.got)

	// the preferred guard takes it over: both learn, each its own entries
	otherNotified.got = nil
	assert.Nil(t, bindingMgr.AddBinding(preferred, model.BindingManagementRequestCallType{
		ClientAddress: preferredLC.Address(), ServerAddress: server.Address(),
	}))
	if assert.Len(t, otherNotified.got, 1) {
		assert.Empty(t, otherNotified.got[0])
	}
	assert.Equal(t, [][]model.BindingManagementEntryDataType{{preferredEntry}}, preferredNotified.got)

	// a release is told too
	preferredNotified.got = nil
	assert.Nil(t, bindingMgr.RemoveBinding(preferred, model.BindingManagementDeleteCallType{
		ClientAddress: preferredLC.Address(), ServerAddress: server.Address(),
	}))
	if assert.Len(t, preferredNotified.got, 1) {
		assert.Empty(t, preferredNotified.got[0])
	}

	// nothing changed, nothing told
	preferredNotified.got = nil
	assert.Nil(t, bindingMgr.RemoveBinding(preferred, model.BindingManagementDeleteCallType{
		ClientAddress: preferredLC.Address(), ServerAddress: server.Address(),
	}))
	assert.Empty(t, preferredNotified.got)

	assert.Nil(t, bindingMgr.AddBinding(quiet, model.BindingManagementRequestCallType{
		ClientAddress: quietLC.Address(), ServerAddress: quietServer.Address(),
	}))
}
