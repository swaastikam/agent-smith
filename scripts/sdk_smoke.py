#!/usr/bin/env python3
"""Smoke test: OpenAI Python SDK against local Agent-Smith gateway."""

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

    print("== basic chat ==")
    basic = client.chat.completions.create(
        model="gpt-4o",
        messages=[{"role": "user", "content": "hello"}],
    )
    content = basic.choices[0].message.content
    print("assistant:", content)
    if not content:
        print("expected non-empty assistant content", file=sys.stderr)
        return 1

    print("\n== tool call ==")
    tool_resp = client.chat.completions.create(
        model="gpt-4o",
        messages=[{"role": "user", "content": "What is the weather in Boston?"}],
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
    tool_calls = tool_resp.choices[0].message.tool_calls
    if not tool_calls:
        print("expected tool_calls in response", file=sys.stderr)
        return 1

    first = tool_calls[0]
    print("tool_call id:", first.id)
    print("function name:", first.function.name)
    print("function arguments:", first.function.arguments)

    if first.function.arguments != '{"location":"Boston"}':
        print("unexpected arguments encoding", file=sys.stderr)
        return 1

    print("\nSDK smoke passed")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
