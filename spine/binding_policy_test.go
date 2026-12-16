package spine

import (
	"sync"
	"testing"

	"github.com/enbility/spine-go/api"
	"github.com/enbility/spine-go/mocks"
	"github.com/enbility/spine-go/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
)

type bindingEvents struct {
	mux    sync.Mutex
	events []api.EventPayload
}

func (b *bindingEvents) HandleEvent(payload api.EventPayload) {
	if payload.EventType != api.EventTypeBindingChange {
		return
	}
	b.mux.Lock()
	defer b.mux.Unlock()
	b.events = append(b.events, payload)
}

func (b *bindingEvents) take() []api.EventPayload {
	b.mux.Lock()
	defer b.mux.Unlock()
	events := b.events
	b.events = nil
	return events
}

type bindingPolicySetup struct {
	localDevice *DeviceLocal
	server      api.FeatureLocalInterface
	preferred   *DeviceRemote
	other       *DeviceRemote
	preferredLC api.FeatureRemoteInterface
	otherLC     api.FeatureRemoteInterface
	events      *bindingEvents
}

func newBindingPolicySetup(t *testing.T) *bindingPolicySetup {
	senderMock := mocks.NewSenderInterface(t)
	senderMock.On("Notify", mock.Anything, mock.Anything, mock.Anything).Return(nil, nil).Maybe()

	localDevice, localEntity := createLocalDeviceAndEntity(1)
	_, server := createLocalFeatures(localEntity, model.FeatureTypeTypeLoadControl, "")

	preferred := createRemoteDevice(localDevice, "preferred", senderMock)
	preferredLC, _ := createRemoteEntityAndFeature(preferred, 1, model.FeatureTypeTypeLoadControl, "")
	other := createRemoteDevice(localDevice, "other", senderMock)
	otherLC, _ := createRemoteEntityAndFeature(other, 1, model.FeatureTypeTypeLoadControl, "")
	localDevice.AddRemoteDeviceForSki(preferred.ski, preferred)
	localDevice.AddRemoteDeviceForSki(other.ski, other)

	events := &bindingEvents{}
	assert.Nil(t, localDevice.events.subscribe(api.EventHandlerLevelCore, events))

	return &bindingPolicySetup{
		localDevice: localDevice,
		server:      server,
		preferred:   preferred,
		other:       other,
		preferredLC: preferredLC,
		otherLC:     otherLC,
		events:      events,
	}
}

func (s *bindingPolicySetup) bind(remote *DeviceRemote, client api.FeatureRemoteInterface) *model.ErrorType {
	msg := api.Message{
		Cmd: model.CmdType{
			NodeManagementBindingRequestCall: NewNodeManagementBindingRequestCallType(
				client.Address(), s.server.Address(), model.FeatureTypeTypeLoadControl),
		},
		CmdClassifier: model.CmdClassifierTypeCall,
		DeviceRemote:  remote,
		FeatureRemote: client,
	}
	return s.localDevice.NodeManagement().HandleMessage(&msg)
}

func (s *bindingPolicySetup) unbind(remote *DeviceRemote, client api.FeatureRemoteInterface) *model.ErrorType {
	msg := api.Message{
		Cmd: model.CmdType{
			NodeManagementBindingDeleteCall: NewNodeManagementBindingDeleteCallType(
				client.Address(), s.server.Address()),
		},
		CmdClassifier: model.CmdClassifierTypeCall,
		DeviceRemote:  remote,
		FeatureRemote: client,
	}
	return s.localDevice.NodeManagement().HandleMessage(&msg)
}

func (s *bindingPolicySetup) bound(client api.FeatureRemoteInterface) bool {
	return s.localDevice.BindingManager().HasBinding(client.Address(), s.server.Address())
}

// without a policy, a server feature keeps one binding, as before
func TestBindingPolicy_DefaultRefusesSecondBinding(t *testing.T) {
	s := newBindingPolicySetup(t)

	assert.Nil(t, s.bind(s.other, s.otherLC))
	err := s.bind(s.preferred, s.preferredLC)
	if assert.NotNil(t, err) {
		assert.Equal(t, model.ErrorNumberTypeGeneralError, err.ErrorNumber)
		assert.Contains(t, err.String(), "the server feature already has a binding")
	}
	assert.True(t, s.bound(s.otherLC))
	assert.False(t, s.bound(s.preferredLC))
}

// the arbitration of an ERC: the preferred energy guard takes the binding
// from another one, the other is refused while the preferred one holds it,
// and binds once the preferred one released it
func TestBindingPolicy_PreferredGuardTakesBinding(t *testing.T) {
	s := newBindingPolicySetup(t)

	var requests []api.BindingRequest
	s.localDevice.BindingManager().SetBindingPolicy(func(request api.BindingRequest) (api.BindingDecision, *model.ErrorType) {
		requests = append(requests, request)
		if request.RemoteDevice.Ski() == s.preferred.Ski() {
			return api.BindingDecisionReplace, nil
		}
		for _, binding := range request.Existing {
			if *binding.ClientAddress.Device == *s.preferred.Address() {
				return api.BindingDecisionRefuse, nil
			}
		}
		return api.BindingDecisionAccept, nil
	})

	// the other guard binds first
	assert.Nil(t, s.bind(s.other, s.otherLC))
	assert.True(t, s.bound(s.otherLC))
	if assert.Len(t, requests, 1) {
		assert.Equal(t, s.other.Ski(), requests[0].RemoteDevice.Ski())
		assert.Equal(t, s.server.Address(), requests[0].ServerFeature.Address())
		assert.Equal(t, s.otherLC.Address(), requests[0].ClientFeature.Address())
		assert.Equal(t, s.otherLC.Address(), requests[0].ClientAddress)
		assert.Equal(t, s.server.Address(), requests[0].ServerAddress)
		assert.Empty(t, requests[0].Existing)
	}
	events := s.events.take()
	if assert.Len(t, events, 1) {
		assert.Equal(t, api.ElementChangeAdd, events[0].ChangeType)
	}

	// the preferred guard takes it over
	assert.Nil(t, s.bind(s.preferred, s.preferredLC))
	assert.True(t, s.bound(s.preferredLC))
	assert.False(t, s.bound(s.otherLC))
	if assert.Len(t, requests, 2) {
		assert.Len(t, requests[1].Existing, 1)
	}
	events = s.events.take()
	if assert.Len(t, events, 2) {
		assert.Equal(t, api.ElementChangeRemove, events[0].ChangeType)
		assert.Equal(t, s.other.Ski(), events[0].Ski)
		assert.Equal(t, api.ElementChangeAdd, events[1].ChangeType)
		assert.Equal(t, s.preferred.Ski(), events[1].Ski)
	}

	// the other guard is refused, with errorNumber 7 (SPINE 7.3.2)
	err := s.bind(s.other, s.otherLC)
	if assert.NotNil(t, err) {
		assert.Equal(t, model.ErrorNumberTypeCommandRejected, err.ErrorNumber)
	}
	assert.False(t, s.bound(s.otherLC))
	assert.Empty(t, s.events.take())

	// once the preferred guard released it, the other one binds
	assert.Nil(t, s.unbind(s.preferred, s.preferredLC))
	assert.Nil(t, s.bind(s.other, s.otherLC))
	assert.True(t, s.bound(s.otherLC))

	// and the preferred guard gets it back when it asks again
	s.events.take()
	assert.Nil(t, s.bind(s.preferred, s.preferredLC))
	assert.True(t, s.bound(s.preferredLC))
	assert.False(t, s.bound(s.otherLC))
	assert.Len(t, s.events.take(), 2)
}

// a policy decides the error the requester gets
func TestBindingPolicy_RefuseWithOwnError(t *testing.T) {
	s := newBindingPolicySetup(t)

	s.localDevice.BindingManager().SetBindingPolicy(func(request api.BindingRequest) (api.BindingDecision, *model.ErrorType) {
		return api.BindingDecisionRefuse, model.NewErrorType(model.ErrorNumberTypeGeneralError, "not now")
	})

	err := s.bind(s.other, s.otherLC)
	if assert.NotNil(t, err) {
		assert.Equal(t, model.ErrorNumberTypeGeneralError, err.ErrorNumber)
		assert.Equal(t, "not now", string(*err.Description))
	}
	assert.False(t, s.bound(s.otherLC))

	// AddBinding says why
	addErr := s.localDevice.BindingManager().AddBinding(s.other, model.BindingManagementRequestCallType{
		ClientAddress: s.otherLC.Address(), ServerAddress: s.server.Address(),
	})
	var refused *api.BindingRefusedError
	if assert.ErrorAs(t, addErr, &refused) {
		assert.Equal(t, "not now", string(*refused.Err.Description))
	}
}

// a policy may permit several bindings on a feature
func TestBindingPolicy_AcceptSeveral(t *testing.T) {
	s := newBindingPolicySetup(t)

	s.localDevice.BindingManager().SetBindingPolicy(func(request api.BindingRequest) (api.BindingDecision, *model.ErrorType) {
		return api.BindingDecisionAccept, nil
	})

	assert.Nil(t, s.bind(s.other, s.otherLC))
	assert.Nil(t, s.bind(s.preferred, s.preferredLC))
	assert.True(t, s.bound(s.otherLC))
	assert.True(t, s.bound(s.preferredLC))

	// clearing the policy restores the default
	s.localDevice.BindingManager().SetBindingPolicy(nil)
	assert.Nil(t, s.unbind(s.preferred, s.preferredLC))
	assert.NotNil(t, s.bind(s.preferred, s.preferredLC))
}

// requests that come at once still leave one binding on the feature
func TestBindingPolicy_ConcurrentRequestsKeepOneBinding(t *testing.T) {
	for range 50 {
		s := newBindingPolicySetup(t)

		var wg sync.WaitGroup
		wg.Add(2)
		go func() { defer wg.Done(); _ = s.bind(s.other, s.otherLC) }()
		go func() { defer wg.Done(); _ = s.bind(s.preferred, s.preferredLC) }()
		wg.Wait()

		assert.Len(t, s.localDevice.BindingManager().BindingsForFeatureAddress(*s.server.Address()), 1)
	}
}
