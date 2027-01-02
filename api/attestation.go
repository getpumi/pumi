// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package api

import (
	attestationv1alpha1 "form31.dev/form31/api/gen/form31/attestation/v1alpha1"
	"google.golang.org/protobuf/encoding/protojson"
)

// TrunkReportJSON returns the protojson of the report of the trunk check,
// which f31 verify prints (trunk-check TRK-005).
func TrunkReportJSON(report *attestationv1alpha1.TrunkReport) ([]byte, error) {
	return protojson.MarshalOptions{Multiline: true}.Marshal(report)
}
