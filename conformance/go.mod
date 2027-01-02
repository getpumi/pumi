// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

module form31.dev/form31/conformance

go 1.26.0

toolchain go1.27.4

replace form31.dev/form31/api => ../api

require (
	form31.dev/form31/api v0.0.0-00010101000000-000000000000
	google.golang.org/protobuf v1.36.12
)
