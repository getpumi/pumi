// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package api

import (
	attestationv1alpha1 "getpumi.dev/pumi/api/gen/pumi/attestation/v1alpha1"
	"google.golang.org/protobuf/encoding/protojson"
)

// TrunkReportJSON returns the protojson of the report of the trunk check,
// which pumi verify prints (trunk-check TRK-005).
func TrunkReportJSON(report *attestationv1alpha1.TrunkReport) ([]byte, error) {
	return protojson.MarshalOptions{Multiline: true}.Marshal(report)
}
