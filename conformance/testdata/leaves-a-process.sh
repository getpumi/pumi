#!/bin/sh
# SPDX-License-Identifier: Apache-2.0
# SPDX-FileCopyrightText: The Form 31 Authors

# An adapter that leaves a process behind that holds none of its output, and
# writes its process id to the file left.
sleep 600 >/dev/null 2>&1 &
echo $! > left
