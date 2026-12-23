// The examples are data, not code: the page sends the spec and input strings to
// the Go engine untouched, so what ships here is exactly what the engine sees.
// Every entry is exercised by a build script before deploy, because a playground
// whose own examples do not run is worse than no playground.
window.GOLT_EXAMPLES = [
	{
		group: "shift",
		name: "Rename two fields",
		note: "In a shift spec the left key is the input path and the right value is the output path. Writing them the other way round is the first mistake everyone makes.",
		spec: `[
  {
    "operation": "shift",
    "spec": {
      "customer": { "name": "clientName" },
      "order": { "amount": "total" }
    }
  }
]`,
		input: `{
  "customer": { "name": "ACME" },
  "order": { "amount": 42 }
}`
	},
	{
		group: "shift",
		name: "Keep only what the spec names",
		note: "A shift is a whitelist: anything the spec does not mention is dropped, which is how a document is trimmed before it leaves the service.",
		spec: `[
  {
    "operation": "shift",
    "spec": {
      "id": "id",
      "name": "name"
    }
  }
]`,
		input: `{
  "id": 7,
  "name": "ACME",
  "secret": "do not ship this"
}`
	},
	{
		group: "shift",
		name: "Pass a document through unchanged",
		note: "The & on the right means the key that matched on the left, so a single wildcard copies a document while still going through the shift.",
		spec: `[
  {
    "operation": "shift",
    "spec": {
      "*": "&"
    }
  }
]`,
		input: `{
  "a": 1,
  "b": { "c": 2 }
}`
	},
	{
		group: "default",
		name: "Fill in missing values",
		note: "default writes a value only where the document has none, so a field the caller supplied is never overwritten.",
		spec: `[
  {
    "operation": "default",
    "spec": {
      "currency": "USD",
      "status": "new"
    }
  }
]`,
		input: `{
  "status": "accepted"
}`
	},
	{
		group: "default",
		name: "Create a nested branch",
		note: "A default can build a branch that does not exist yet, which is how optional sections of a message get their shape.",
		spec: `[
  {
    "operation": "default",
    "spec": {
      "audit": { "source": "api", "version": 1 }
    }
  }
]`,
		input: `{
  "id": 7
}`
	},
	{
		group: "remove",
		name: "Drop a credential",
		note: "An empty string on the right removes the key that matched. This is the usual last step before a document is logged or forwarded.",
		spec: `[
  {
    "operation": "remove",
    "spec": {
      "password": ""
    }
  }
]`,
		input: `{
  "user": "acme",
  "password": "s3cret"
}`
	},
	{
		group: "remove",
		name: "Drop a nested field",
		note: "The path is written as nested objects, and the leaf carries the empty string.",
		spec: `[
  {
    "operation": "remove",
    "spec": {
      "customer": { "token": "" }
    }
  }
]`,
		input: `{
  "customer": { "name": "ACME", "token": "abc" }
}`
	},
	{
		group: "sort",
		name: "Sort members alphabetically",
		note: "Member order is part of the answer in JOLT, so a sort is a real transform rather than a formatting choice.",
		spec: `[
  {
    "operation": "sort",
    "spec": {}
  }
]`,
		input: `{
  "zebra": 1,
  "apple": 2,
  "mango": 3
}`
	},
	{
		group: "cardinality",
		name: "Wrap a scalar in an array",
		note: "MANY normalises a value that may be either a scalar or a list into a list, which spares the receiver a branch.",
		spec: `[
  {
    "operation": "cardinality",
    "spec": {
      "tags": "MANY"
    }
  }
]`,
		input: `{
  "tags": "urgent"
}`
	},
	{
		group: "cardinality",
		name: "Unwrap a one-element array",
		note: "ONE is the other direction: a list of one becomes the value itself.",
		spec: `[
  {
    "operation": "cardinality",
    "spec": {
      "tag": "ONE"
    }
  }
]`,
		input: `{
  "tag": ["urgent"]
}`
	},
	{
		group: "modify-overwrite-beta",
		name: "Normalise a string",
		note: "Functions are written with a leading =, and @(1,field) reads a field from one level up. The result replaces whatever was there.",
		spec: `[
  {
    "operation": "modify-overwrite-beta",
    "spec": {
      "email": "=toLower(@(1,email))",
      "name": "=trim(@(1,name))"
    }
  }
]`,
		input: `{
  "email": "ACME@Example.COM",
  "name": "  ACME  "
}`
	},
	{
		group: "modify-overwrite-beta",
		name: "Join a list into one string",
		note: "join takes the separator first and the list second, which is the shape most spec-driven string building ends up needing.",
		spec: `[
  {
    "operation": "modify-overwrite-beta",
    "spec": {
      "label": "=join('-',@(1,parts))"
    }
  }
]`,
		input: `{
  "parts": ["ACME", "2026", "07"]
}`
	},
	{
		group: "modify-default-beta",
		name: "Compute only when absent",
		note: "The default variant of modify leaves an existing value alone and only fills a gap, so a caller-supplied value always wins.",
		spec: `[
  {
    "operation": "modify-default-beta",
    "spec": {
      "displayName": "=concat(@(1,first),' ',@(1,last))"
    }
  }
]`,
		input: `{
  "first": "Ada",
  "last": "Lovelace"
}`
	},
	{
		group: "chainr",
		name: "Shift, then default, then modify",
		note: "A chainr spec is an array: each step receives what the previous one produced, which is how a real conversion rule set is assembled.",
		spec: `[
  {
    "operation": "shift",
    "spec": {
      "customer": { "name": "clientName" },
      "order": { "amount": "total" }
    }
  },
  {
    "operation": "default",
    "spec": {
      "currency": "USD"
    }
  },
  {
    "operation": "modify-overwrite-beta",
    "spec": {
      "clientName": "=toUpper(@(1,clientName))"
    }
  }
]`,
		input: `{
  "customer": { "name": "acme" },
  "order": { "amount": 42 }
}`
	},
	{
		group: "optimize",
		name: "Merge adjacent default and remove steps",
		note: "Two adjacent default steps and two adjacent remove steps touch disjoint literal keys, so the Optimize tab can merge each run into one step (4 -> 2) with the same output. Open Optimize to see the applied merge-steps rewrite and its verified gate.",
		spec: `[
  {
    "operation": "default",
    "spec": {
      "currency": "USD",
      "status": "new"
    }
  },
  {
    "operation": "default",
    "spec": {
      "channel": "api"
    }
  },
  {
    "operation": "remove",
    "spec": {
      "debug": ""
    }
  },
  {
    "operation": "remove",
    "spec": {
      "trace": ""
    }
  }
]`,
		input: `{
  "status": "accepted",
  "debug": "secret",
  "trace": "line"
}`
	},
	{
		group: "optimize",
		name: "Share a repeated lookup dispatch",
		note: "Two legacy constant dispatch nodes repeat the same US/FR dictionary alongside an ordinary copy rule. Open Optimize to see lookup-shape-dedupe rewrite the shift into gather, dictionary and scatter shifts: the dictionary is stored once and bytes shrink, while the step count grows from 1 to 3.",
		spec: `[
  {
    "operation": "shift",
    "spec": {
      "orderId": "orderId",
      "shipper": {
        "US": {
          "#(United States)": "shipperCountry"
        },
        "FR": {
          "#(France)": "shipperCountry"
        },
        "*": {
          "@(1)": "shipperCountry"
        }
      },
      "consignee": {
        "US": {
          "#(United States)": "consigneeCountry"
        },
        "FR": {
          "#(France)": "consigneeCountry"
        },
        "*": {
          "@(1)": "consigneeCountry"
        }
      }
    }
  }
]`,
		input: `{
  "orderId": "A1",
  "shipper": "US",
  "consignee": "FR"
}`
	},
	{
		group: "lift",
		name: "Lift a table-generated spec",
		note: "This is the shape mapping.Compile emits for a stock mapping table with a copy, a lookup and a default; the final remove only deletes compiler scaffolding. Open Lift to see the three steps accepted and a mapping table proposed (the lookup name is synthesized because the compiled spec carries only the expanded entries).",
		spec: `[
  {
    "operation": "shift",
    "spec": {
      "order": {
        "id": "orderId"
      },
      "country": {
        "#(_golt_p1)": "_golt_mapping.p1",
        "\\\\U\\\\S": {
          "#(United States)": "countryName"
        },
        "\\\\F\\\\R": {
          "#(France)": "countryName"
        },
        "*": {
          "@(1)": "countryName"
        }
      }
    }
  },
  {
    "operation": "default",
    "spec": {
      "currency": "USD"
    }
  },
  {
    "operation": "remove",
    "spec": {
      "_golt_mapping": ""
    }
  }
]`,
		input: `{
  "order": {"id": "A1"},
  "country": "US"
}`
	},
	{
		group: "mapping",
		mode: "mapping",
		name: "Compile a mapping table",
		note: "A mapping table names source and target paths with optional functions, lookups, defaults and drops; reusable rule groups can be declared under templates and inserted with expand. It compiles to a chainr spec of stock operations (lookup rules call a registered function by default, or expand into plain shift rules with mode \"stock\"): switch the output pane to Compiled spec to see it, or to Trace to see which input no rule claimed.",
		spec: `{
  "rules": [
    {"from": "order.id", "to": "orderId"},
    {"from": "items[].sku", "to": "lines[].code"},
    {"to": "lines[].quantity", "fn": "toInteger", "from": "items[].qty"},
    {"to": "lines[].label", "fn": "concat", "args": [
      {"from": "items[].sku"}, {"value": "-"}, {"from": "items[].unit"}
    ]},
    {"to": "currency", "default": "USD"},
    {"from": "order.secret", "drop": true}
  ]
}`,
		input: `{
  "order": {"id": "A1", "secret": "hidden", "note": "unmapped"},
  "items": [
    {"sku": "X", "qty": "2", "unit": "kg"},
    {"sku": "Y", "qty": "5", "unit": "box"}
  ]
}`
	},
	{
		group: "mapping",
		mode: "mapping",
		name: "Trace coverage gaps",
		note: "The Trace view reports the other direction as well: order.reference is a rule the input never exercised, and order.note is input no rule claimed. Both are visible before the table reaches production.",
		spec: `{
  "rules": [
    {"from": "order.id", "to": "orderId"},
    {"from": "order.reference", "to": "reference"},
    {"from": "items[].sku", "to": "codes"},
    {"to": "currency", "default": "USD"}
  ]
}`,
		input: `{
  "order": {"id": "A1", "note": "extra"},
  "items": [
    {"sku": "X"},
    {"sku": "Y"}
  ]
}`
	},
	{
		group: "mapping",
		mode: "mapping",
		name: "Visualise a relation graph",
		note: "The Graph view draws the same relations the engine exports: input paths and templates on the left, rules in the middle, outputs and lookup tables on the right. Click a node to highlight its neighbours, filter by kind, or switch to Mermaid and DOT to copy the graph as text.",
		spec: `{
  "templates": {
    "rename": {"params": ["src", "dst"], "rules": [{"from": "{src}", "to": "{dst}"}]}
  },
  "lookups": {
    "country": {"entries": {"US": "United States", "FR": "France"}},
    "countryCode": {"reverseOf": "country"}
  },
  "rules": [
    {"expand": "rename", "with": {"src": "order.id", "dst": "orderId"}},
    {"from": "country", "to": "region", "lookup": "country", "unknown": "drop"},
    {"from": "countryName", "to": "countryCode", "lookup": "countryCode", "unknown": "keep"},
    {"to": "currency", "default": "USD"},
    {"from": "ccy", "to": "currency"}
  ]
}`,
		input: `{
  "order": {"id": "A1"},
  "country": "US",
  "countryName": "France",
  "ccy": "EUR"
}`
	}
];
