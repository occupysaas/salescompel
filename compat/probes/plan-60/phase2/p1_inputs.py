# Phase 2.1: create the input fields on Account (real deploy).
import common
common.clear()
for n, b in common.INPUTS.items(): common.field_file(n, b)
print(common.deploy())
