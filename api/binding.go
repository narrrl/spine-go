package api

import "github.com/enbility/spine-go/model"

type BindingEntry struct {
	Id            uint64
	LocalFeature  FeatureLocalInterface
	RemoteFeature FeatureRemoteInterface
}

// BindingDecision is what a BindingPolicy decides on a binding to a local server feature
type BindingDecision uint

const (
	// BindingDecisionAccept adds the binding and keeps the existing bindings of the server feature
	BindingDecisionAccept BindingDecision = iota
	// BindingDecisionRefuse does not add the binding
	BindingDecisionRefuse
	// BindingDecisionReplace removes the existing bindings of the server feature, then adds the binding
	BindingDecisionReplace
)

// BindingRequest is a binding about to be added to a local server feature
type BindingRequest struct {
	// the remote device holding the client feature
	RemoteDevice DeviceRemoteInterface
	// the local server feature
	ServerFeature FeatureLocalInterface
	// the remote client feature
	ClientFeature FeatureRemoteInterface
	// the binding as requested, with all device addresses set
	ClientAddress *model.FeatureAddressType
	ServerAddress *model.FeatureAddressType
	// the bindings the server feature has now
	Existing []model.BindingManagementEntryDataType
}

// BindingPolicy decides on every binding to a local server feature, which
// SPINE Protocol Specification 7.3.1 leaves to the server ("MAY limit the
// number of bindings", "MAY deny a binding request").
//
// With BindingDecisionRefuse the returned error is what the requester gets
// in its result; nil means errorNumber 7 (command rejected), as SPINE
// Protocol Specification 7.3.2 asks for a declined binding request.
//
// The policy is called while the binding manager holds its lock: it must not
// add or remove bindings itself.
type BindingPolicy func(request BindingRequest) (BindingDecision, *model.ErrorType)

// BindingRefusedError is returned by AddBinding when the binding policy
// refused the binding; Err is sent to the requester
type BindingRefusedError struct {
	Err *model.ErrorType
}

func (e *BindingRefusedError) Error() string {
	return e.Err.String()
}
