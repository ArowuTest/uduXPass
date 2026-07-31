#!/usr/bin/env python3
import base64, subprocess, tarfile, io
from pathlib import Path
PATCH = """PLACEHOLDER"""
NEWFILES = """PLACEHOLDER"""
root=Path(__file__).resolve().parents[2]
subprocess.run(["git","apply","--whitespace=fix","-"], input=base64.b64decode(PATCH), cwd=root, check=True)
with tarfile.open(fileobj=io.BytesIO(base64.b64decode(NEWFILES)), mode="r:gz") as tf:
    tf.extractall(root)
print("final hardening patch applied")
