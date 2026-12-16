package spine

import (
	"testing"

	"github.com/enbility/spine-go/model"
	"github.com/enbility/spine-go/util"
	"github.com/stretchr/testify/assert"
)

// while the detailed discovery of a new connection rebuilds the features of
// entity 0, or without entity 0, the accessors answer nothing instead of
// panicking
func TestDeviceRemote_AccessorsBeforeDiscovery(t *testing.T) {
	localDevice := NewDeviceLocal("brand", "model", "serial", "code", "address", model.DeviceTypeTypeEnergyManagementSystem, model.NetworkManagementFeatureSetTypeSmart)
	remote := NewDeviceRemote(localDevice, "ski", nil)
	remote.UpdateDevice(&model.NetworkManagementDeviceDescriptionDataType{
		DeviceAddress: &model.DeviceAddressType{Device: util.Ptr(model.AddressDeviceType("remote"))},
	})

	// entity 0 without its NodeManagement feature, as between
	// RemoveAllFeatures and AddFeature in AddEntityAndFeatures
	remote.Entity(DeviceInformationAddressEntity).RemoveAllFeatures()
	assert.NotPanics(t, func() { assert.Nil(t, remote.UseCases()) })

	// no entity 0 at all
	remote.RemoveEntityByAddress(DeviceInformationAddressEntity)

	assert.NotPanics(t, func() { assert.Nil(t, remote.UseCases()) })
	assert.NotPanics(t, func() { assert.Nil(t, remote.FeatureByAddress(nil)) })
	assert.NotPanics(t, func() {
		assert.Nil(t, remote.FeatureByEntityTypeAndRole(nil, model.FeatureTypeTypeNodeManagement, model.RoleTypeSpecial))
	})
}
