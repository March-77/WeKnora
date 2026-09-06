"""One-time no-echo local credential provisioning; values only enter via stdin.

Never pass keys as command arguments. Does not overwrite an existing key file.
"""
import getpass
import os
from pathlib import Path
import subprocess

from cloud_preflight import KEY_FILE


def main():
    if KEY_FILE.exists():
        print("Credential file already exists; refusing to overwrite.")
        return 2
    keys = {}
    for name in ("DEEPSEEK_API_KEY", "SILICONFLOW_API_KEY"):
        value = getpass.getpass(name + " (hidden): ").strip()
        if not value or "\n" in value or "\r" in value:
            print("Missing or invalid credential; no file written.")
            return 2
        keys[name] = value
    KEY_FILE.parent.mkdir(parents=True, exist_ok=True)
    # Restrict the directory before creating the file on Windows.
    if os.name == "nt":
        principal = subprocess.check_output(["whoami"], text=True).strip()
        subprocess.run(["icacls", str(KEY_FILE.parent), "/inheritance:r", "/grant:r", principal + ":(OI)(CI)F"],
                       check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    fd = os.open(KEY_FILE, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    with os.fdopen(fd, "w", encoding="utf-8", newline="\n") as stream:
        for name, value in keys.items():
            stream.write(name + "=" + value + "\n")
    print("Credential file configured; both variables present. Values not displayed.")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
