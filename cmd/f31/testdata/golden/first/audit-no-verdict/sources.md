<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
# audit-no-verdict

The conformance audit's output has a reason and no verdict. `conformance.audit` counts no passing and no failing verdict, the conformance gate is denied, `gate.conformance.retry` forbids the retry although the gate has attempts left, and the plan escalates to a person (requirement JDG-002 of the change check-by-another-model).
