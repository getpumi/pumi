// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

// Package runner is the runner component. It claims invocations from the
// control plane and runs them on a worker.
//
// Import rule: it may import the standard library, internal/shared, the api
// module (form31.dev/form31/api), the third-party modules on its allowlist and
// its own subpackages. It never imports another component or anything under
// cmd/. Only the main packages under cmd/ import more than one component.
package runner
