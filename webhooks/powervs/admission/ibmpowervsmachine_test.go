/*
Copyright 2022 The Kubernetes Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package powervs

import (
	"context"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"

	infrav1 "sigs.k8s.io/cluster-api-provider-ibmcloud/api/powervs/v1beta3"

	. "github.com/onsi/gomega"
)

func TestIBMPowerVSMachine_default(t *testing.T) {
	g := NewWithT(t)
	powervsMachine := &infrav1.IBMPowerVSMachine{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "capi-machine",
			Namespace: "default",
		},
		Spec: infrav1.IBMPowerVSMachineSpec{
			MemoryGiB:  4,
			Processors: intstr.FromString("0.5"),
			Image: infrav1.IBMPowerVSMachineImage{
				Type:      infrav1.ImageSourceTypeReference,
				Reference: infrav1.ResourceIdentifier{ID: "capi-image"},
			},
		},
	}
	g.Expect((&IBMPowerVSMachine{}).Default(context.Background(), powervsMachine)).ToNot(HaveOccurred())
	g.Expect(powervsMachine.Spec.SystemType).To(BeEquivalentTo("s1022"))
	g.Expect(powervsMachine.Spec.ProcessorType).To(BeEquivalentTo(infrav1.PowerVSProcessorTypeShared))
}

func TestIBMPowerVSMachine_create(t *testing.T) {
	tests := []struct {
		name           string
		powerVSMachine *infrav1.IBMPowerVSMachine
		wantErr        bool
	}{
		{
			name: "Should fail to validate IBMPowerVSMachine - incorrect spec values",
			powerVSMachine: &infrav1.IBMPowerVSMachine{
				Spec: infrav1.IBMPowerVSMachineSpec{
					Workspace:     infrav1.ResourceIdentifier{ID: "capi-si-id"},
					SystemType:    "a890",
					ProcessorType: "unknown",
					Network: infrav1.ResourceIdentifier{
						ID:   "capi-net-id",
						Name: "capi-net",
					},
				},
			},
			wantErr: true,
		},
		{
			name: "Should fail to validate IBMPowerVSMachine - no Image type specified in Spec",
			powerVSMachine: &infrav1.IBMPowerVSMachine{
				Spec: infrav1.IBMPowerVSMachineSpec{
					Workspace:     infrav1.ResourceIdentifier{ID: "capi-si-id"},
					SystemType:    "e1080",
					ProcessorType: infrav1.PowerVSProcessorTypeShared,
					Network: infrav1.ResourceIdentifier{
						Name: "capi-net",
					},
				},
			},
			wantErr: true,
		},
		{
			name: "Should fail to validate IBMPowerVSMachine - invalid Image type specified in Spec",
			powerVSMachine: &infrav1.IBMPowerVSMachine{
				Spec: infrav1.IBMPowerVSMachineSpec{
					Workspace:     infrav1.ResourceIdentifier{ID: "capi-si-id"},
					SystemType:    "e1080",
					ProcessorType: infrav1.PowerVSProcessorTypeShared,
					Network: infrav1.ResourceIdentifier{
						Name: "capi-net",
					},
					Image: infrav1.IBMPowerVSMachineImage{
						Type: "invalid",
					},
				},
			},
			wantErr: true,
		},
		{
			name: "Should fail to validate IBMPowerVSMachine - Both ID and Name specified in Image Reference",
			powerVSMachine: &infrav1.IBMPowerVSMachine{
				Spec: infrav1.IBMPowerVSMachineSpec{
					Workspace:     infrav1.ResourceIdentifier{ID: "capi-si-id"},
					SystemType:    "e1080",
					ProcessorType: infrav1.PowerVSProcessorTypeShared,
					Network: infrav1.ResourceIdentifier{
						Name: "capi-net",
					},
					Image: infrav1.IBMPowerVSMachineImage{
						Type: infrav1.ImageSourceTypeReference,
						Reference: infrav1.ResourceIdentifier{
							ID:   "capi-image-id",
							Name: "capi-image",
						},
					},
				},
			},
			wantErr: true,
		},
		{
			name: "Should fail to validate IBMPowerVSMachine - invalid memory and processor values",
			powerVSMachine: &infrav1.IBMPowerVSMachine{
				Spec: infrav1.IBMPowerVSMachineSpec{
					Workspace:     infrav1.ResourceIdentifier{ID: "capi-si-id"},
					SystemType:    "e1080",
					ProcessorType: infrav1.PowerVSProcessorTypeShared,
					Network: infrav1.ResourceIdentifier{
						Name: "capi-net",
					},
					Image: infrav1.IBMPowerVSMachineImage{
						Type:      infrav1.ImageSourceTypeReference,
						Reference: infrav1.ResourceIdentifier{Name: "capi-image"},
					},
					Processors: intstr.FromString("two"),
					MemoryGiB:  int32(-4),
				},
			},
			wantErr: true,
		},
		{
			name: "Should successfully validate IBMPowerVSMachine - valid spec with Reference image",
			powerVSMachine: &infrav1.IBMPowerVSMachine{
				Spec: infrav1.IBMPowerVSMachineSpec{
					Workspace:     infrav1.ResourceIdentifier{ID: "capi-si-id"},
					SystemType:    "e1080",
					ProcessorType: infrav1.PowerVSProcessorTypeShared,
					Network: infrav1.ResourceIdentifier{
						Name: "capi-net",
					},
					Image: infrav1.IBMPowerVSMachineImage{
						Type:      infrav1.ImageSourceTypeReference,
						Reference: infrav1.ResourceIdentifier{ID: "capi-image-id"},
					},
					Processors: intstr.FromString("0.25"),
					MemoryGiB:  4,
				},
			},
			wantErr: false,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			machine := tc.powerVSMachine.DeepCopy()
			machine.ObjectMeta = metav1.ObjectMeta{
				GenerateName: "capi-machine-",
				Namespace:    "default",
			}

			if err := testEnv.Create(ctx, machine); (err != nil) != tc.wantErr {
				t.Errorf("ValidateCreate() error = %v, wantErr %v", err, tc.wantErr)
			}
		})
	}
}

func TestIBMPowerVSMachine_update(t *testing.T) {
	tests := []struct {
		name              string
		oldPowerVSMachine *infrav1.IBMPowerVSMachine
		newPowerVSMachine *infrav1.IBMPowerVSMachine
		wantErr           bool
	}{
		{
			name: "Should fail to update IBMPowerVSMachine with invalid ProcessorType",
			oldPowerVSMachine: &infrav1.IBMPowerVSMachine{
				Spec: infrav1.IBMPowerVSMachineSpec{
					Workspace:     infrav1.ResourceIdentifier{ID: "capi-si-id"},
					SystemType:    "e1080",
					ProcessorType: infrav1.PowerVSProcessorTypeShared,
					MemoryGiB:     4,
					Processors:    intstr.FromString("0.25"),
					Network: infrav1.ResourceIdentifier{
						Name: "capi-net",
					},
					Image: infrav1.IBMPowerVSMachineImage{
						Type:      infrav1.ImageSourceTypeReference,
						Reference: infrav1.ResourceIdentifier{ID: "capi-image-id"},
					},
				},
			},
			newPowerVSMachine: &infrav1.IBMPowerVSMachine{
				Spec: infrav1.IBMPowerVSMachineSpec{
					Workspace:     infrav1.ResourceIdentifier{ID: "capi-si-id"},
					SystemType:    "e1050",
					ProcessorType: "invalid",
					MemoryGiB:     4,
					Processors:    intstr.FromString("0.25"),
					Network: infrav1.ResourceIdentifier{
						Name: "capi-net",
					},
					Image: infrav1.IBMPowerVSMachineImage{
						Type:      infrav1.ImageSourceTypeReference,
						Reference: infrav1.ResourceIdentifier{ID: "capi-image-id"},
					},
				},
			},
			wantErr: true,
		},
		{
			name: "Should fail to update IBMPowerVSMachine with invalid Network",
			oldPowerVSMachine: &infrav1.IBMPowerVSMachine{
				Spec: infrav1.IBMPowerVSMachineSpec{
					Workspace:     infrav1.ResourceIdentifier{ID: "capi-si-id"},
					SystemType:    "e1080",
					ProcessorType: infrav1.PowerVSProcessorTypeShared,
					MemoryGiB:     4,
					Processors:    intstr.FromString("0.25"),
					Network: infrav1.ResourceIdentifier{
						Name: "capi-net",
					},
					Image: infrav1.IBMPowerVSMachineImage{
						Type:      infrav1.ImageSourceTypeReference,
						Reference: infrav1.ResourceIdentifier{ID: "capi-image-id"},
					},
				},
			},
			newPowerVSMachine: &infrav1.IBMPowerVSMachine{
				Spec: infrav1.IBMPowerVSMachineSpec{
					Workspace:     infrav1.ResourceIdentifier{ID: "capi-si-id"},
					SystemType:    "e1080",
					ProcessorType: infrav1.PowerVSProcessorTypeShared,
					MemoryGiB:     4,
					Processors:    intstr.FromString("0.25"),
					Network: infrav1.ResourceIdentifier{
						Name: "capi-net",
						ID:   "capi-net-ID",
					},
					Image: infrav1.IBMPowerVSMachineImage{
						Type:      infrav1.ImageSourceTypeReference,
						Reference: infrav1.ResourceIdentifier{ID: "capi-image-id"},
					},
				},
			},
			wantErr: true,
		},
		{
			name: "Should fail to update IBMPowerVSMachine with invalid Image - both ID and Name",
			oldPowerVSMachine: &infrav1.IBMPowerVSMachine{
				Spec: infrav1.IBMPowerVSMachineSpec{
					Workspace:     infrav1.ResourceIdentifier{ID: "capi-si-id"},
					SystemType:    "e1080",
					ProcessorType: infrav1.PowerVSProcessorTypeShared,
					MemoryGiB:     4,
					Processors:    intstr.FromString("0.25"),
					Network: infrav1.ResourceIdentifier{
						Name: "capi-net",
					},
					Image: infrav1.IBMPowerVSMachineImage{
						Type:      infrav1.ImageSourceTypeReference,
						Reference: infrav1.ResourceIdentifier{ID: "capi-image-id"},
					},
				},
			},
			newPowerVSMachine: &infrav1.IBMPowerVSMachine{
				Spec: infrav1.IBMPowerVSMachineSpec{
					Workspace:     infrav1.ResourceIdentifier{ID: "capi-si-id"},
					SystemType:    "e1080",
					ProcessorType: infrav1.PowerVSProcessorTypeShared,
					MemoryGiB:     4,
					Processors:    intstr.FromString("0.25"),
					Network: infrav1.ResourceIdentifier{
						Name: "capi-net",
					},
					Image: infrav1.IBMPowerVSMachineImage{
						Type: infrav1.ImageSourceTypeReference,
						Reference: infrav1.ResourceIdentifier{
							ID:   "capi-image-id",
							Name: "capi-image",
						},
					},
				},
			},
			wantErr: true,
		},
		{
			name: "Should fail to update IBMPowerVSMachine with invalid memory",
			oldPowerVSMachine: &infrav1.IBMPowerVSMachine{
				Spec: infrav1.IBMPowerVSMachineSpec{
					Workspace:     infrav1.ResourceIdentifier{ID: "capi-si-id"},
					SystemType:    "e1080",
					ProcessorType: infrav1.PowerVSProcessorTypeShared,
					MemoryGiB:     4,
					Processors:    intstr.FromString("0.25"),
					Network: infrav1.ResourceIdentifier{
						Name: "capi-net",
					},
					Image: infrav1.IBMPowerVSMachineImage{
						Type:      infrav1.ImageSourceTypeReference,
						Reference: infrav1.ResourceIdentifier{ID: "capi-image-id"},
					},
				},
			},
			newPowerVSMachine: &infrav1.IBMPowerVSMachine{
				Spec: infrav1.IBMPowerVSMachineSpec{
					Workspace:     infrav1.ResourceIdentifier{ID: "capi-si-id"},
					SystemType:    "e1080",
					ProcessorType: infrav1.PowerVSProcessorTypeShared,
					MemoryGiB:     int32(-8),
					Processors:    intstr.FromString("0.25"),
					Network: infrav1.ResourceIdentifier{
						Name: "capi-net",
					},
					Image: infrav1.IBMPowerVSMachineImage{
						Type:      infrav1.ImageSourceTypeReference,
						Reference: infrav1.ResourceIdentifier{ID: "capi-image-id"},
					},
				},
			},
			wantErr: true,
		},
		{
			name: "Should fail to update IBMPowerVSMachine with invalid processors",
			oldPowerVSMachine: &infrav1.IBMPowerVSMachine{
				Spec: infrav1.IBMPowerVSMachineSpec{
					Workspace:     infrav1.ResourceIdentifier{ID: "capi-si-id"},
					SystemType:    "e1080",
					ProcessorType: infrav1.PowerVSProcessorTypeShared,
					MemoryGiB:     4,
					Processors:    intstr.FromString("0.25"),
					Network: infrav1.ResourceIdentifier{
						Name: "capi-net",
					},
					Image: infrav1.IBMPowerVSMachineImage{
						Type:      infrav1.ImageSourceTypeReference,
						Reference: infrav1.ResourceIdentifier{ID: "capi-image-id"},
					},
				},
			},
			newPowerVSMachine: &infrav1.IBMPowerVSMachine{
				Spec: infrav1.IBMPowerVSMachineSpec{
					Workspace:     infrav1.ResourceIdentifier{ID: "capi-si-id"},
					SystemType:    "e1080",
					ProcessorType: infrav1.PowerVSProcessorTypeShared,
					MemoryGiB:     4,
					Processors:    intstr.FromString("two"),
					Network: infrav1.ResourceIdentifier{
						Name: "capi-net",
					},
					Image: infrav1.IBMPowerVSMachineImage{
						Type:      infrav1.ImageSourceTypeReference,
						Reference: infrav1.ResourceIdentifier{ID: "capi-image-id"},
					},
				},
			},
			wantErr: true,
		},
		{
			name: "Should successfully update IBMPowerVSMachine",
			oldPowerVSMachine: &infrav1.IBMPowerVSMachine{
				Spec: infrav1.IBMPowerVSMachineSpec{
					Workspace:     infrav1.ResourceIdentifier{ID: "capi-si-id"},
					SystemType:    "e1080",
					ProcessorType: infrav1.PowerVSProcessorTypeShared,
					MemoryGiB:     4,
					Processors:    intstr.FromString("0.25"),
					Network: infrav1.ResourceIdentifier{
						Name: "capi-net",
					},
					Image: infrav1.IBMPowerVSMachineImage{
						Type:      infrav1.ImageSourceTypeReference,
						Reference: infrav1.ResourceIdentifier{ID: "capi-image-id"},
					},
				},
			},
			newPowerVSMachine: &infrav1.IBMPowerVSMachine{
				Spec: infrav1.IBMPowerVSMachineSpec{
					Workspace:     infrav1.ResourceIdentifier{ID: "capi-si-id"},
					SystemType:    "e1080",
					ProcessorType: infrav1.PowerVSProcessorTypeShared,
					MemoryGiB:     8,
					Processors:    intstr.FromString("0.25"),
					Network: infrav1.ResourceIdentifier{
						Name: "capi-net",
					},
					Image: infrav1.IBMPowerVSMachineImage{
						Type:      infrav1.ImageSourceTypeReference,
						Reference: infrav1.ResourceIdentifier{ID: "capi-image-id"},
					},
				},
			},
			wantErr: false,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			machine := tc.oldPowerVSMachine.DeepCopy()
			machine.ObjectMeta = metav1.ObjectMeta{
				GenerateName: "capi-machine-",
				Namespace:    "default",
			}
			if err := testEnv.Create(ctx, machine); err != nil {
				t.Errorf("failed to create machine: %v", err)
			}
			machine.Spec = tc.newPowerVSMachine.Spec
			if err := testEnv.Update(ctx, machine); (err != nil) != tc.wantErr {
				t.Errorf("ValidateUpdate() error = %v, wantErr %v", err, tc.wantErr)
			}
		})
	}
}

func TestIBMPowerVSMachine_ValidateDelete(t *testing.T) {
	g := NewWithT(t)
	machine := &infrav1.IBMPowerVSMachine{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "capi-machine",
			Namespace: "default",
		},
		Spec: infrav1.IBMPowerVSMachineSpec{
			Workspace:     infrav1.ResourceIdentifier{ID: "capi-si-id"},
			SystemType:    "e1080",
			ProcessorType: infrav1.PowerVSProcessorTypeShared,
			MemoryGiB:     4,
			Processors:    intstr.FromString("0.25"),
			Network: infrav1.ResourceIdentifier{
				Name: "capi-net",
			},
			Image: infrav1.IBMPowerVSMachineImage{
				Type:      infrav1.ImageSourceTypeReference,
				Reference: infrav1.ResourceIdentifier{ID: "capi-image-id"},
			},
		},
	}
	w := &IBMPowerVSMachine{}
	warnings, err := w.ValidateDelete(context.Background(), machine)
	g.Expect(warnings).To(BeNil())
	g.Expect(err).NotTo(HaveOccurred())
}

func TestIBMPowerVSMachine_default_dedicated_processors(t *testing.T) {
	g := NewWithT(t)
	// When ProcessorType is Dedicated and Processors is zero, the default should be 1 (int).
	powervsMachine := &infrav1.IBMPowerVSMachine{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "capi-machine-dedicated",
			Namespace: "default",
		},
		Spec: infrav1.IBMPowerVSMachineSpec{
			ProcessorType: infrav1.PowerVSProcessorTypeDedicated,
			Image: infrav1.IBMPowerVSMachineImage{
				Type:      infrav1.ImageSourceTypeReference,
				Reference: infrav1.ResourceIdentifier{ID: "capi-image"},
			},
		},
	}
	g.Expect((&IBMPowerVSMachine{}).Default(context.Background(), powervsMachine)).ToNot(HaveOccurred())
	g.Expect(powervsMachine.Spec.Processors).To(Equal(intstr.FromInt32(1)))
	g.Expect(powervsMachine.Spec.SystemType).To(BeEquivalentTo(defaultSystemType))
}

func TestIBMPowerVSMachine_default_shared_processors_zero(t *testing.T) {
	g := NewWithT(t)
	// When ProcessorType is Shared and Processors is zero, the default should be "0.25".
	powervsMachine := &infrav1.IBMPowerVSMachine{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "capi-machine-shared-zero",
			Namespace: "default",
		},
		Spec: infrav1.IBMPowerVSMachineSpec{
			ProcessorType: infrav1.PowerVSProcessorTypeShared,
			Image: infrav1.IBMPowerVSMachineImage{
				Type:      infrav1.ImageSourceTypeReference,
				Reference: infrav1.ResourceIdentifier{ID: "capi-image"},
			},
		},
	}
	g.Expect((&IBMPowerVSMachine{}).Default(context.Background(), powervsMachine)).ToNot(HaveOccurred())
	g.Expect(powervsMachine.Spec.Processors).To(Equal(intstr.FromString("0.25")))
}
