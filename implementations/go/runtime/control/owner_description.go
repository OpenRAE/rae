package control

import "github.com/OpenRAE/rae/implementations/go/runtime/profile"

// OwnerDescription contains construction facts from an admitted runtime.
type OwnerDescription struct {
	TargetName               string
	TargetRef                string
	Profile                  profile.ID
	Supervision              Supervision
	RunScope                 string
	ParticipantViewsGoverned bool
}

// OwnerInfo returns the target, core profile, and supervision of a live owner.
func OwnerInfo(plane ControlPlane) (OwnerDescription, error) {
	owner, err := admittedOwner(plane)
	if err != nil {
		return OwnerDescription{}, err
	}
	if err := owner.lifecycleReady(); err != nil {
		return OwnerDescription{}, err
	}
	return OwnerDescription{
		TargetName: owner.target.name, TargetRef: owner.targetRef(),
		Profile: owner.operatingProfile, Supervision: owner.supervision, RunScope: owner.scope,
		ParticipantViewsGoverned: componentPresent(owner.crossing),
	}, nil
}

func admittedOwner(plane ControlPlane) (*runtimeOwner, error) {
	owner, ok := plane.(*runtimeOwner)
	if !ok || owner == nil {
		return nil, invalidCommand()
	}
	return owner, nil
}
