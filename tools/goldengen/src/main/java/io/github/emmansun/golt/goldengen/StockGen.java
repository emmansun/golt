/*
 * Copyright 2025 The golt Authors
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */
package io.github.emmansun.golt.goldengen;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.fasterxml.jackson.databind.node.ObjectNode;
import io.joltcommunity.jolt.Chainr;

import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.Paths;
import java.util.ArrayList;
import java.util.Comparator;
import java.util.List;
import java.util.Map;
import java.util.TreeMap;

/**
 * Runs the stock chainr specs compiled from golt mapping tables through the
 * reference implementation and writes one JSON record per line.
 *
 * <p>The input is the case file {@code tools/stockcases} produces: one record
 * per input document, carrying the mapping table, the compiled spec and the
 * input. Each output record keeps those fields and adds the value JOLT
 * actually produced as {@code expected}. golt's replay test then compiles the
 * same table, checks the compiled spec is the one recorded here, and compares
 * its own transform output with {@code expected}.
 *
 * <p>Usage: {@code StockGen <stock-cases.jsonl> <out.jsonl>}
 */
public final class StockGen {

    private static final ObjectMapper MAPPER = new ObjectMapper();

    private StockGen() {
    }

    public static void main(String[] args) throws IOException {
        if (args.length < 2) {
            System.err.println("usage: StockGen <stock-cases.jsonl> <out.jsonl>");
            System.exit(2);
        }
        Path casesPath = Paths.get(args[0]);
        Path out = Paths.get(args[1]);
        if (!Files.isRegularFile(casesPath)) {
            System.err.println("not a file: " + casesPath);
            System.exit(2);
        }

        List<ObjectNode> records = new ArrayList<>();
        for (String line : Files.readAllLines(casesPath, StandardCharsets.UTF_8)) {
            if (line.isBlank()) {
                continue;
            }
            ObjectNode node = (ObjectNode) MAPPER.readTree(line);
            String id = node.path("id").asText();
            Object spec = MAPPER.treeToValue(node.get("spec"), Object.class);
            Object input = MAPPER.treeToValue(node.get("input"), Object.class);
            Object actual;
            try {
                actual = Chainr.fromSpec(spec).transform(input);
            } catch (Throwable t) {
                System.err.println("case " + id + " failed: " + t);
                System.exit(1);
                return;
            }
            ObjectNode record = MAPPER.createObjectNode();
            record.put("id", id);
            record.put("op", node.path("op").asText());
            record.put("fixture", node.path("fixture").asText());
            record.set("input", node.get("input"));
            record.set("table", node.get("table"));
            record.set("spec", node.get("spec"));
            record.set("expected", canonicalTree(actual));
            records.add(record);
        }
        records.sort(Comparator.comparing(r -> r.get("id").asText()));

        StringBuilder sb = new StringBuilder(records.size() * 512);
        for (ObjectNode record : records) {
            sb.append(MAPPER.writeValueAsString(record)).append('\n');
        }
        Path parent = out.toAbsolutePath().getParent();
        if (parent != null) {
            Files.createDirectories(parent);
        }
        Files.write(out, sb.toString().getBytes(StandardCharsets.UTF_8));
        System.out.printf("wrote %d records to %s%n", records.size(), out);
    }

    /**
     * Serializes with object keys sorted, like GoldenGen: member order is not
     * part of JOLT's contract, and sorting on the object graph keeps the
     * numeric types JOLT produced.
     */
    private static JsonNode canonicalTree(Object value) {
        return MAPPER.valueToTree(sortKeys(value));
    }

    private static Object sortKeys(Object value) {
        if (value instanceof Map<?, ?> map) {
            Map<String, Object> sorted = new TreeMap<>();
            map.forEach((key, child) -> sorted.put(String.valueOf(key), sortKeys(child)));
            return sorted;
        }
        if (value instanceof List<?> list) {
            List<Object> copy = new ArrayList<>(list.size());
            list.forEach(child -> copy.add(sortKeys(child)));
            return copy;
        }
        return value;
    }
}
