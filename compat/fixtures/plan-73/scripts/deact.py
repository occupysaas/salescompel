#!/usr/bin/env python3
"""Deactivates P73 W4 while two records wait on it, then edits one of them."""
import json
from run import update, say, use
from timed import PARTS, STATE
use("timed_deact", {"Opportunity": [p.replace("<active>true</active>", "<active>false</active>") for p in PARTS if "P73 W4" in p or "P73_W4" in p]})
say("edit one", update("Opportunity", json.loads(STATE.read_text())["deact edited"], Amount=7))
