package spine

import (
	"sync"
	"testing"
	"time"

	"github.com/enbility/spine-go/api"
	"github.com/enbility/spine-go/model"
	"github.com/stretchr/testify/assert"
)

// Both sides of a connection subscribe at the same time, so the table of
// subscriptions is changed from several goroutines at once. Every subscription
// that was accepted has to be in it afterwards, and none that was removed.
func Test_SubscriptionManager_ConcurrentChanges(t *testing.T) {
	const features, rounds = 8, 200

	localDevice := NewDeviceLocal("brand", "model", "serial", "code", "address", model.DeviceTypeTypeEnergyManagementSystem, model.NetworkManagementFeatureSetTypeSmart)
	entity := NewEntityLocal(localDevice, model.EntityTypeTypeCEM, []model.AddressEntityType{1}, time.Second*4)
	localDevice.AddEntity(entity)
	server := entity.GetOrAddFeature(model.FeatureTypeTypeDeviceDiagnosis, model.RoleTypeServer)

	remoteDevice := NewDeviceRemote(localDevice, "test", NewSender(&WriteMessageHandler{}))
	address := model.AddressDeviceType("remoteDevice")
	remoteDevice.UpdateDevice(&model.NetworkManagementDeviceDescriptionDataType{
		DeviceAddress: &model.DeviceAddressType{Device: &address},
	})
	remoteEntity := NewEntityRemote(remoteDevice, model.EntityTypeTypeEVSE, []model.AddressEntityType{1})
	remoteEntity.Address().Device = &address
	remoteDevice.AddEntity(remoteEntity)

	var clients []api.FeatureRemoteInterface
	for range features {
		client := NewFeatureRemote(remoteEntity.NextFeatureId(), remoteEntity, model.FeatureTypeTypeDeviceDiagnosis, model.RoleTypeClient)
		client.Address().Device = &address
		remoteEntity.AddFeature(client)
		clients = append(clients, client)
	}

	sut := NewSubscriptionManager(localDevice)
	atOnce := func(change func(client api.FeatureRemoteInterface) error) {
		var wg sync.WaitGroup
		start := make(chan struct{})
		for _, client := range clients {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				assert.NoError(t, change(client))
			}()
		}
		close(start)
		wg.Wait()
	}

	for round := range rounds {
		atOnce(func(client api.FeatureRemoteInterface) error {
			return sut.AddSubscription(remoteDevice, model.SubscriptionManagementRequestCallType{
				ClientAddress: client.Address(),
				ServerAddress: server.Address(),
			})
		})
		if !assert.Len(t, sut.SubscriptionsForRemoteDevice(remoteDevice), features, "round %d: added", round) {
			return
		}

		atOnce(func(client api.FeatureRemoteInterface) error {
			return sut.RemoveSubscription(remoteDevice, model.SubscriptionManagementDeleteCallType{
				ClientAddress: client.Address(),
				ServerAddress: server.Address(),
			})
		})
		if !assert.Empty(t, sut.SubscriptionsForRemoteDevice(remoteDevice), "round %d: removed", round) {
			return
		}
	}
}
