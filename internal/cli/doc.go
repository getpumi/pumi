// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

// Package cli is the command-line interface component that cmd/f31 runs.
//
// Import rule: it may import the standard library, internal/shared, the api
// module (form31.dev/form31/api), the third-party modules on its allowlist and
// its own subpackages. It never imports another component or anything under
// cmd/. Only the main packages under cmd/ import more than one component.
package cli
