// Licensed to the Apache Software Foundation (ASF) under one
// or more contributor license agreements.  See the NOTICE file
// distributed with this work for additional information
// regarding copyright ownership.  The ASF licenses this file
// to you under the Apache License, Version 2.0 (the
// "License"); you may not use this file except in compliance
// with the License.  You may obtain a copy of the License at
//
//   http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing,
// software distributed under the License is distributed on an
// "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
// KIND, either express or implied.  See the License for the
// specific language governing permissions and limitations
// under the License.

"use client";

type QoSPickerProps = {
  options: string[];
  qos: string[];
  onChange: (qos: string[]) => void;
};

export function QoSPicker({ options, qos, onChange }: QoSPickerProps) {
  const names = [...new Set([...options, ...qos])];
  if (names.length === 0) {
    return <p className="text-sm text-muted-foreground">The cluster has no QoS defined.</p>;
  }
  return (
    <div className="flex flex-wrap gap-x-4 gap-y-2">
      {names.map((name) => (
        <label key={name} className="flex items-center gap-2 text-sm">
          <input
            type="checkbox"
            checked={qos.includes(name)}
            onChange={(e) =>
              onChange(e.target.checked ? [...qos, name] : qos.filter((q) => q !== name))
            }
          />
          {name}
        </label>
      ))}
    </div>
  );
}
