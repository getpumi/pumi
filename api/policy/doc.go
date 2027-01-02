// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

// Package policy holds Form 31's Cedar schema (decision 0141): one Form 31
// namespace whose actions declare in their context the facts of the catalog
// in form31.dev/form31/api/facts and the profile settings their gates read,
// the core invariants (decision 0142), the forbid policies that no lower
// policy set can loosen, and the core policies of the workflow actions
// (decisions 0169 to 0171).
package policy
