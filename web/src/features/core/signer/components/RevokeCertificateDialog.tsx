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

import * as React from "react";
import { Button } from "@/shared/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/shared/ui/dialog";
import { Input } from "@/shared/ui/input";
import { Label } from "@/shared/ui/label";

const MAX_REASON_LENGTH = 255;

export type RevokeCertificateDialogProps = {
  serialNumber: number;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onSubmit: (reason: string) => void;
  isPending: boolean;
  error?: string | null;
};

export function RevokeCertificateDialog({
  serialNumber,
  open,
  onOpenChange,
  onSubmit,
  isPending,
  error,
}: RevokeCertificateDialogProps) {
  const [reason, setReason] = React.useState("");
  const trimmedReason = reason.trim();
  const reasonLength = Array.from(trimmedReason).length;
  const reasonIsValid = reasonLength <= MAX_REASON_LENGTH;

  React.useEffect(() => {
    if (!open) setReason("");
  }, [open]);

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!isPending) onOpenChange(next);
      }}
    >
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Revoke certificate?</DialogTitle>
          <DialogDescription>
            This revokes certificate serial {serialNumber} and cannot be undone. Login nodes refuse
            it at once.
          </DialogDescription>
        </DialogHeader>
        <form
          className="space-y-4"
          onSubmit={(e) => {
            e.preventDefault();
            if (!reasonIsValid || isPending) return;
            onSubmit(trimmedReason);
          }}
        >
          <div className="space-y-2">
            <Label htmlFor="revoke-reason">Reason</Label>
            <Input
              id="revoke-reason"
              value={reason}
              onChange={(e) => setReason(e.target.value)}
              placeholder="Why is this certificate being revoked?"
              aria-describedby="revoke-reason-help"
              aria-invalid={reasonLength > MAX_REASON_LENGTH}
              disabled={isPending}
            />
            <div
              id="revoke-reason-help"
              className="flex justify-between gap-3 text-xs text-muted-foreground"
            >
              <span>
                {reasonLength > MAX_REASON_LENGTH
                  ? `Reason must be ${MAX_REASON_LENGTH} characters or fewer.`
                  : "Optional."}
              </span>
              <span>{Math.max(0, MAX_REASON_LENGTH - reasonLength)} remaining</span>
            </div>
          </div>
          {error ? <p className="text-sm text-destructive">{error}</p> : null}
          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              disabled={isPending}
              onClick={() => onOpenChange(false)}
            >
              Cancel
            </Button>
            <Button type="submit" variant="destructive" disabled={isPending || !reasonIsValid}>
              {isPending ? "Revoking…" : "Confirm revoke"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
