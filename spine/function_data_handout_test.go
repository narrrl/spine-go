package spine

import (
	"sync"
	"testing"

	"github.com/enbility/spine-go/model"
	"github.com/enbility/spine-go/util"
	"github.com/stretchr/testify/assert"
)

func handoutMeasurement(id uint, value int64) model.MeasurementDataType {
	return model.MeasurementDataType{
		MeasurementId: util.Ptr(model.MeasurementIdType(id)),
		ValueType:     util.Ptr(model.MeasurementValueTypeTypeValue),
		Value:         model.NewScaledNumberType(float64(value)),
	}
}

func partialFilter() *model.FilterType {
	return &model.FilterType{CmdControl: &model.CmdControlType{Partial: &model.ElementTagType{}}}
}

// the data a full reply set is handed to the event handlers: a later notify
// must not change it
func TestFunctionData_StoredDataIsNotChangedByLaterUpdates(t *testing.T) {
	sut := NewFunctionData[model.MeasurementListDataType](model.FunctionTypeMeasurementListData)

	full := &model.MeasurementListDataType{
		MeasurementData: []model.MeasurementDataType{handoutMeasurement(1, 10), handoutMeasurement(2, 20)},
	}
	_, err := sut.UpdateData(false, true, full, nil, nil, nil)
	assert.Nil(t, err)

	handedOut := sut.DataCopy()

	partial := &model.MeasurementListDataType{
		MeasurementData: []model.MeasurementDataType{handoutMeasurement(1, 11), handoutMeasurement(3, 30)},
	}
	_, err = sut.UpdateData(false, true, partial, partialFilter(), nil, nil)
	assert.Nil(t, err)

	// the full reply as handed to the event handlers
	assert.Len(t, full.MeasurementData, 2)
	assert.Equal(t, 10.0, full.MeasurementData[0].Value.GetValue())
	// and a copy taken before
	assert.Len(t, handedOut.MeasurementData, 2)
	assert.Equal(t, 10.0, handedOut.MeasurementData[0].Value.GetValue())

	// the stored data has the update
	current := sut.DataCopy()
	assert.Len(t, current.MeasurementData, 3)
	assert.Equal(t, 11.0, current.MeasurementData[0].Value.GetValue())

	// a copy taken now is not changed by the next update either
	_, err = sut.UpdateData(false, true, &model.MeasurementListDataType{
		MeasurementData: []model.MeasurementDataType{handoutMeasurement(1, 12)},
	}, partialFilter(), nil, nil)
	assert.Nil(t, err)
	assert.Equal(t, 11.0, current.MeasurementData[0].Value.GetValue())
}

// a handler reading the data of an event while the next notify is merged
// (go test -race)
func TestFunctionData_ReadWhileUpdating(t *testing.T) {
	sut := NewFunctionData[model.MeasurementListDataType](model.FunctionTypeMeasurementListData)

	full := &model.MeasurementListDataType{
		MeasurementData: []model.MeasurementDataType{handoutMeasurement(1, 10), handoutMeasurement(2, 20)},
	}
	_, _ = sut.UpdateData(false, true, full, nil, nil, nil)
	copied := sut.DataCopy()

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for range 100 {
			for _, item := range full.MeasurementData {
				_ = item.Value.GetValue()
			}
			for _, item := range copied.MeasurementData {
				_ = item.Value.GetValue()
			}
		}
	}()
	go func() {
		defer wg.Done()
		for i := range 100 {
			_, _ = sut.UpdateData(false, true, &model.MeasurementListDataType{
				MeasurementData: []model.MeasurementDataType{handoutMeasurement(1, int64(i))},
			}, partialFilter(), nil, nil)
		}
	}()
	wg.Wait()
}
