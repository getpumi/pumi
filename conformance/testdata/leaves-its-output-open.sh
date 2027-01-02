#!/bin/sh
# SPDX-License-Identifier: Apache-2.0
# SPDX-FileCopyrightText: The Form 31 Authors

# An adapter that leaves a process behind that holds its output open, and writes
# its process id to the file left.
sleep 600 &
echo $! > left
