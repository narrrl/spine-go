package util

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

type cloneItem struct {
	Id    *uint
	Names []string
	Inner *cloneItem
	Any   any
	Map   map[string]*int
}

func TestClone(t *testing.T) {
	assert.Nil(t, Clone[cloneItem](nil))

	source := &cloneItem{
		Id:    Ptr(uint(1)),
		Names: []string{"a", "b"},
		Inner: &cloneItem{Id: Ptr(uint(2))},
		Any:   []int{1},
		Map:   map[string]*int{"x": Ptr(3)},
	}
	clone := Clone(source)
	assert.Equal(t, source, clone)

	*clone.Id = 10
	clone.Names[0] = "z"
	*clone.Inner.Id = 20
	clone.Any.([]int)[0] = 9
	*clone.Map["x"] = 30

	assert.Equal(t, uint(1), *source.Id)
	assert.Equal(t, "a", source.Names[0])
	assert.Equal(t, uint(2), *source.Inner.Id)
	assert.Equal(t, 1, source.Any.([]int)[0])
	assert.Equal(t, 3, *source.Map["x"])
}
