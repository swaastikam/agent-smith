#!/usr/bin/env python3
"""Smoke test: OpenAI Python SDK Responses API against local Agent-Smith gateway."""

from __future__ import annotations

import os
import sys

try:
    from openai import OpenAI
except ImportError:
    print("Install the OpenAI SDK: pip install openai", file=sys.stderr)
    sys.exit(1)


BASE_URL = os.environ.get("GATEWAY_BASE_URL", "http://localhost:8081/v1")
TENANT_ID = os.environ.get("GATEWAY_TENANT_ID", "acme")


def main() -> int:
    client = OpenAI(
        base_url=BASE_URL,
        api_key="dummy",
        default_headers={"X-Tenant-ID": TENANT_ID},
    )

    print("== basic responses ==")
    basic = client.responses.create(
        model="gpt-4o",
        input="hello",
    )
    output = basic.output
    if not output:
        print("expected output items", file=sys.stderr)
        return 1
    print("output types:", [item.type for item in output])

    print("\n== tool call ==")
    tool_resp = client.responses.create(
        model="gpt-4o",
        input="What is the weather in Boston?",
        tools=[
            {
                "type": "function",
                "function": {
                    "name": "get_weather",
                    "description": "Get weather for a location",
                    "parameters": {
                        "type": "object",
                        "properties": {
                            "location": {"type": "string"},
                        },
                        "required": ["location"],
                    },
                },
            }
        ],
    )
    function_calls = [item for item in tool_resp.output if item.type == "function_call"]
    if not function_calls:
        print("expected function_call output item", file=sys.stderr)
        return 1

    first = function_calls[0]
    print("call_id:", first.call_id)
    print("name:", first.name)
    print("arguments:", first.arguments)

    if first.arguments != '{"location":"Boston"}':
        print("unexpected arguments encoding", file=sys.stderr)
        return 1

    print("\nResponses SDK smoke passed")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
