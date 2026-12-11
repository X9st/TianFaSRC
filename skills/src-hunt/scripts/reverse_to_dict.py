#!/usr/bin/env python3
"""
reverse_to_dict.py - Sync reverse-engineered API paths to fuzz dictionaries.

Reads _api_extraction.json from wxapkg or APK (jadx-cli) reverse output and
appends new API paths to the appropriate fuzz dictionary files under
bin/.

Usage:
    python reverse_to_dict.py --extraction <path>/_api_extraction.json --dict-dir ../bin --system-type alumni
    python reverse_to_dict.py --extraction <path>/_api_extraction.json --dict-dir ../bin --system-type property
    python reverse_to_dict.py --extraction <path>/_api_extraction.json --dict-dir ../bin --system-type spring_boot
    python reverse_to_dict.py --extraction <project>/02_reverse/apk/_api_extraction.json --dict-dir ../bin --system-type android
"""

import argparse
import json
import os
import re
import sys


SYSTEM_DICT_MAP = {
    "alumni": {
        "full": "alumni_system_api.txt",
        "generic": "alumni_audit_api.txt",
    },
    "property": {
        "full": "property_api.txt",
        "generic": None,
    },
    "spring_boot": {
        "full": "spring_boot_system_api.txt",
        "generic": None,
    },
    "android": {
        "full": "android_apk_api.txt",
        "generic": None,
    },
}

ACTION_VARIANTS_FILE = "action_variants.txt"

KNOWN_ACTIONS = {
    "list", "myList", "allList", "getList", "getPage", "page",
    "getUserList", "userList", "getApproveUserList", "approveUserList",
    "getApproveList", "approveList", "pendingList", "finishedList",
    "detail", "getDetail", "getInfo", "info",
    "export", "exportExcel", "download", "import", "upload",
    "statistics", "count", "statisticsFinishCount", "statisticsPendingCount",
    "getOrderList", "getApproveOrderList", "myAuditList",
    "add", "save", "create", "update", "edit", "delete", "remove",
    "approve", "reject", "cancel", "submit", "send", "notify",
    "read", "unread", "enable", "disable", "lock", "unlock",
    "reset", "refresh", "verify", "check", "validate",
    "search", "query", "find", "findById", "getById",
    "audiYes", "audiNo", "change_image", "look", "two_submit",
    "searchConfig", "update_avatar", "update_mobile", "update_mobile_wxchat",
    "update_city_industry", "uploadOne", "get_code", "getSysStatus",
    "getTmplId", "getIndustry", "getMajor", "uploadFile",
    "apply", "index",
}


def load_existing_paths(dict_dir, filename):
    existing = set()
    filepath = os.path.join(dict_dir, filename)
    if os.path.exists(filepath):
        with open(filepath, "r", encoding="utf-8") as f:
            for line in f:
                line = line.strip()
                if line and not line.startswith("#"):
                    existing.add(line)
    return existing


def extract_api_paths(extraction_file):
    paths = []
    with open(extraction_file, "r", encoding="utf-8") as f:
        data = json.load(f)

    if isinstance(data, list):
        for item in data:
            if isinstance(item, str):
                paths.append(item)
            elif isinstance(item, dict) and "path" in item:
                paths.append(item["path"])
    elif isinstance(data, dict):
        if "apis" in data:
            for item in data["apis"]:
                if isinstance(item, str):
                    paths.append(item)
                elif isinstance(item, dict) and "path" in item:
                    paths.append(item["path"])
        elif "paths" in data:
            for item in data["paths"]:
                if isinstance(item, str):
                    paths.append(item)
                elif isinstance(item, dict) and "path" in item:
                    paths.append(item["path"])

    return sorted(set(paths))


def extract_prefix(path):
    parts = path.strip("/").split("/")
    if len(parts) >= 3:
        return "/" + "/".join(parts[:3]) + "/"
    elif len(parts) >= 2:
        return "/" + "/".join(parts[:2]) + "/"
    return path


def extract_action(path):
    parts = path.strip("/").split("/")
    if parts:
        return parts[-1]
    return ""


def make_generic_path(path, prefix_to_remove):
    if path.startswith(prefix_to_remove):
        return path[len(prefix_to_remove) - 1:]
    return path


def sync_to_dict(dict_dir, filename, new_paths, existing_paths):
    filepath = os.path.join(dict_dir, filename)
    added = []
    for path in new_paths:
        if path not in existing_paths:
            added.append(path)
            existing_paths.add(path)

    if added:
        with open(filepath, "a", encoding="utf-8") as f:
            for path in sorted(added):
                f.write(path + "\n")

    return added


def sync_action_variants(dict_dir, api_paths):
    filepath = os.path.join(dict_dir, ACTION_VARIANTS_FILE)
    existing = load_existing_paths(dict_dir, ACTION_VARIANTS_FILE)
    new_actions = set()

    for path in api_paths:
        action = extract_action(path)
        if action and action not in existing and action not in KNOWN_ACTIONS:
            new_actions.add(action)

    added = []
    for action in sorted(new_actions):
        if action not in existing:
            added.append(action)
            existing.add(action)

    if added:
        with open(filepath, "a", encoding="utf-8") as f:
            for action in sorted(added):
                f.write(action + "\n")

    return added


def main():
    parser = argparse.ArgumentParser(description="Sync reverse-engineered API paths to fuzz dictionaries")
    parser.add_argument("--extraction", required=True, help="Path to _api_extraction.json")
    parser.add_argument("--dict-dir", required=True, help="Path to bin directory")
    parser.add_argument("--system-type", required=True, choices=list(SYSTEM_DICT_MAP.keys()),
                        help="System type for dictionary selection")
    parser.add_argument("--prefix", default=None, help="URL prefix to remove for generic dict (auto-detected if not specified)")
    args = parser.parse_args()

    if not os.path.exists(args.extraction):
        print(f"ERROR: Extraction file not found: {args.extraction}")
        sys.exit(1)

    if not os.path.exists(args.dict_dir):
        print(f"ERROR: Dict directory not found: {args.dict_dir}")
        sys.exit(1)

    api_paths = extract_api_paths(args.extraction)
    if not api_paths:
        print("No API paths found in extraction file.")
        sys.exit(0)

    print(f"Found {len(api_paths)} API paths in extraction file.")

    dict_config = SYSTEM_DICT_MAP[args.system_type]

    # Sync to full-path dictionary
    full_dict = dict_config["full"]
    existing_full = load_existing_paths(args.dict_dir, full_dict)
    added_full = sync_to_dict(args.dict_dir, full_dict, api_paths, existing_full)
    print(f"\n[{full_dict}] Added {len(added_full)} new paths (total existing: {len(existing_full)})")
    for p in added_full[:10]:
        print(f"  + {p}")
    if len(added_full) > 10:
        print(f"  ... and {len(added_full) - 10} more")

    # Sync to generic-path dictionary
    generic_dict = dict_config.get("generic")
    added_generic = []
    if generic_dict:
        if args.prefix:
            prefix = args.prefix
        else:
            prefix_counts = {}
            for path in api_paths:
                p = extract_prefix(path)
                prefix_counts[p] = prefix_counts.get(p, 0) + 1
            if prefix_counts:
                prefix = max(prefix_counts, key=prefix_counts.get)
            else:
                prefix = ""

        generic_paths = []
        for path in api_paths:
            gp = make_generic_path(path, prefix)
            if gp != path and gp:
                generic_paths.append(gp)

        existing_generic = load_existing_paths(args.dict_dir, generic_dict)
        added_generic = sync_to_dict(args.dict_dir, generic_dict, generic_paths, existing_generic)
        print(f"\n[{generic_dict}] Added {len(added_generic)} new generic paths (prefix removed: {prefix})")
        for p in added_generic[:10]:
            print(f"  + {p}")
        if len(added_generic) > 10:
            print(f"  ... and {len(added_generic) - 10} more")

    # Sync new action variants
    added_actions = sync_action_variants(args.dict_dir, api_paths)
    if added_actions:
        print(f"\n[{ACTION_VARIANTS_FILE}] Added {len(added_actions)} new action variants:")
        for a in added_actions:
            print(f"  + {a}")

    print(f"\nSync complete! Total: {len(added_full)} full paths, {len(added_generic)} generic paths, {len(added_actions)} actions")


if __name__ == "__main__":
    main()
