#!/usr/bin/env python3
#
# Licensed to the Apache Software Foundation (ASF) under one
# or more contributor license agreements. See the NOTICE file
# distributed with this work for additional information
# regarding copyright ownership. The ASF licenses this file
# to you under the Apache License, Version 2.0 (the
# "License"); you may not use this file except in compliance
# with the License. You may obtain a copy of the License at
#
#   http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing,
# software distributed under the License is distributed on an
# "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
# KIND, either express or implied. See the License for the
# specific language governing permissions and limitations
# under the License.
#
# Mock AMIE server for testing the ACCESS-AMIE connector. Generates
# packets that match the canonical AMIE protocol field names (see
# connectors/ACCESS/AMIE-Processor/testdata/*/incoming-request.json for the
# reference shapes). Field names are kept identical to what a real AMIE
# upstream emits so the connector can be exercised end-to-end without a
# decoder shim.

import json
import os
import random
import time
import uuid
from datetime import date, timedelta
from flask import Flask, jsonify, request
from pathlib import Path

app = Flask(__name__)

pending_packets = []
replied_packets = {}
# Seeded from the clock so a restarted mock never reuses ids the connector already stored.
packet_counter = int(time.time())
stats = {"created": 0, "fetched": 0, "replied": 0}

# Maps GrantNumber → Custos project UUID, populated as notify_project_create
# replies arrive. Packets carrying a "__GRANT__<GN>" placeholder for ProjectID
# are held back from /packets until the GrantNumber resolves here.
grant_to_project_id = {}

SCENARIOS_DIR = Path(__file__).parent / "scenarios"
DEV_EMAIL = os.getenv("DEV_EMAIL", "").strip()
# Set to a resource in the Custos cluster catalog so allocations get a partition.
RESOURCE = os.getenv("MOCK_AMIE_RESOURCE", "mock-cluster.example.edu")


def next_id():
    global packet_counter
    packet_counter += 1
    return packet_counter


EXPECTED_REPLY = {
    "request_project_create": "notify_project_create",
    "request_account_create": "notify_account_create",
    "request_project_inactivate": "notify_project_inactivate",
    "request_project_reactivate": "notify_project_reactivate",
    "request_account_inactivate": "notify_account_inactivate",
    "request_account_reactivate": "notify_account_reactivate",
}


def make_packet(packet_type, body, transaction_id=None):
    rec_id = next_id()
    expected = EXPECTED_REPLY.get(packet_type, "inform_transaction_complete")
    return {
        "DATA_TYPE": "Packet",
        "type": packet_type,
        "header": {
            "expected_reply_list": [{"type": expected, "timeout": 30240}],
            "packet_id": 0,
            "trans_rec_id": next_id(),
            "transaction_id": transaction_id or 0,
            "remote_site_name": "TESTSITE",
            "local_site_name": "TGCDB",
            "originating_site_name": "TGCDB",
            "outgoing_flag": 1,
            "packet_rec_id": rec_id,
            "packet_timestamp": time.strftime("%Y-%m-%dT%H:%M:%S.000Z", time.gmtime()),
            "client_state": None,
            "packet_state": "in-progress",
            "client_json": None,
            "transaction_state": "in-progress",
        },
        "body": body,
    }


# ----- Success generators (canonical AMIE protocol field names) -----

def gen_valid_project_create():
    """request_project_create — site is being asked to create a new project.
    Note: AMIE protocol does NOT include ProjectID here; the receiving site
    assigns one and returns it in notify_project_create."""
    gid = str(random.randint(100000, 999999))
    grant = f"TST{random.randint(100000, 999999)}"
    return make_packet("request_project_create", {
        "GrantNumber": grant,
        "PfosNumber": f"PFOS-{grant}",
        "ProjectTitle": f"Mock project {grant}",
        "PiGlobalID": gid,
        "PiFirstName": random.choice(["Alice", "Bob", "Carol", "Dave", "Eve"]),
        "PiLastName": random.choice(["Smith", "Johnson", "Williams", "Brown", "Jones"]),
        "PiEmail": f"user{gid}@example.edu",
        "PiOrganization": "Mock University",
        "PiOrgCode": "MOCK",
        "NsfStatusCode": "AC",
        "PiDnList": [f"/C=US/O=Mock University/CN=User {gid}"],
        "ServiceUnitsAllocated": str(random.randint(1000, 50000)),
        "StartDate": "2026-01-01",
        "EndDate": "2026-12-31",
        "ResourceList": [RESOURCE],
        "RecordID": f"XRAS-{random.randint(100000, 999999)}-{RESOURCE}",
        "AllocationType": "new",
    })


def gen_valid_account_create(grant=None):
    """request_account_create — user requests an account on an existing project.
    With a grant, the ProjectID resolves once that project's create is replied to."""
    gid = str(random.randint(100000, 999999))
    return make_packet("request_account_create", {
        "ProjectID": f"__GRANT__{grant}" if grant else f"PRJ-MOCK{random.randint(1000, 9999)}",
        "GrantNumber": grant or f"TST{random.randint(100000, 999999)}",
        "UserPersonID": f"person-{uuid.uuid4().hex[:8]}",
        "UserGlobalID": gid,
        "UserFirstName": random.choice(["Frank", "Grace", "Heidi", "Ivan", "Judy"]),
        "UserLastName": random.choice(["Davis", "Garcia", "Rodriguez", "Wilson", "Martinez"]),
        "UserEmail": f"user{gid}@example.edu",
        "UserOrganization": "Mock Institute",
        "UserOrgCode": "MI",
        "NsfStatusCode": "GR",
        "UserDnList": [f"/C=US/O=Mock Institute/CN=User {gid}"],
        "ResourceList": [RESOURCE],
    })


def gen_valid_user_modify():
    """request_user_modify — replace user attributes for a known UserGlobalID."""
    gid = str(random.randint(100000, 999999))
    return make_packet("request_user_modify", {
        "ActionType": "replace",
        "ProjectID": f"PRJ-MOCK{random.randint(1000, 9999)}",
        "PersonID": f"person-{uuid.uuid4().hex[:8]}",
        "UserPersonID": f"user-person-{uuid.uuid4().hex[:8]}",
        "UserGlobalID": gid,
        "UserFirstName": "Updated",
        "UserLastName": "Name",
        "UserEmail": f"updated{gid}@example.edu",
        "UserOrganization": "Updated University",
        "UserOrgCode": "UPD",
        "NsfStatusCode": "AC",
    })


def gen_valid_user_modify_delete():
    """request_user_modify — delete a DN from a known user's DN list."""
    gid = str(random.randint(100000, 999999))
    return make_packet("request_user_modify", {
        "ActionType": "delete",
        "PersonID": f"person-{uuid.uuid4().hex[:8]}",
        "UserGlobalID": gid,
        "DnList": [
            f"/C=US/O=Mock Institute/CN=User {gid}",
        ],
    })


def gen_valid_data_account_create():
    """data_account_create — pass DNs for an existing user (looked up by GlobalID)."""
    gid = str(random.randint(100000, 999999))
    return make_packet("data_account_create", {
        "ProjectID": f"PRJ-MOCK{random.randint(1000, 9999)}",
        "PersonID": f"person-{uuid.uuid4().hex[:8]}",
        "GlobalID": gid,
        "DnList": [
            f"/C=US/O=Mock Institute/CN=User {gid}",
            f"/DC=EDU/CN=user{gid}",
        ],
    })


def gen_valid_data_project_create():
    """data_project_create — pass DNs for an existing PI (looked up by GlobalID)."""
    gid = str(random.randint(100000, 999999))
    return make_packet("data_project_create", {
        "ProjectID": f"PRJ-MOCK{random.randint(1000, 9999)}",
        "PersonID": f"person-{uuid.uuid4().hex[:8]}",
        "GlobalID": gid,
        "DnList": [
            f"/C=US/O=Mock University/CN=PI {gid}",
        ],
    })


def gen_valid_project_inactivate():
    return make_packet("request_project_inactivate", {
        "ProjectID": f"PRJ-MOCK{random.randint(1000, 9999)}",
        "PersonID": f"person-{uuid.uuid4().hex[:8]}",
        "ResourceList": [RESOURCE],
        "GrantNumber": f"TST{random.randint(100000, 999999)}",
    })


def gen_valid_project_reactivate():
    return make_packet("request_project_reactivate", {
        "ProjectID": f"PRJ-MOCK{random.randint(1000, 9999)}",
        "PersonID": f"person-{uuid.uuid4().hex[:8]}",
        "ResourceList": [RESOURCE],
        "GrantNumber": f"TST{random.randint(100000, 999999)}",
    })


def gen_valid_account_inactivate():
    return make_packet("request_account_inactivate", {
        "ProjectID": f"PRJ-MOCK{random.randint(1000, 9999)}",
        "PersonID": f"person-{uuid.uuid4().hex[:8]}",
        "ResourceList": [RESOURCE],
    })


def gen_valid_account_reactivate():
    return make_packet("request_account_reactivate", {
        "ProjectID": f"PRJ-MOCK{random.randint(1000, 9999)}",
        "PersonID": f"person-{uuid.uuid4().hex[:8]}",
        "ResourceList": [RESOURCE],
    })


def gen_valid_person_merge():
    primary = str(random.randint(100000, 999999))
    secondary = str(random.randint(100000, 999999))
    return make_packet("request_person_merge", {
        "KeepGlobalID": primary,
        "KeepPersonID": f"person-keep-{uuid.uuid4().hex[:8]}",
        "DeleteGlobalID": secondary,
        "DeletePersonID": f"person-delete-{uuid.uuid4().hex[:8]}",
        "MergeReason": "Duplicate person records",
    })


def gen_inform_transaction_complete():
    """Canonical fields: StatusCode, Message, DetailCode."""
    return make_packet("inform_transaction_complete", {
        "StatusCode": "Success",
        "Message": "OK",
        "DetailCode": "1",
    })


# ----- Failure generators (intentionally malformed) -----

def gen_missing_global_id():
    """request_account_create with no UserGlobalID."""
    return make_packet("request_account_create", {
        "ProjectID": f"PRJ-FAIL{random.randint(1000, 9999)}",
        "GrantNumber": f"FAIL{random.randint(100000, 999999)}",
        "UserFirstName": "NoGlobalID",
        "UserLastName": "User",
        "UserEmail": "noglobal@example.edu",
        "ResourceList": [RESOURCE],
    })


def gen_missing_grant_number():
    """request_project_create with no GrantNumber."""
    return make_packet("request_project_create", {
        "PiGlobalID": str(random.randint(100000, 999999)),
        "PiFirstName": "NoGrant",
        "PiLastName": "User",
        "PiEmail": "nogrant@example.edu",
        "NsfStatusCode": "AC",
        "ResourceList": [RESOURCE],
    })


def gen_missing_pi_global_id():
    """request_project_create with no PiGlobalID."""
    return make_packet("request_project_create", {
        "GrantNumber": f"NOPI{random.randint(100000, 999999)}",
        "PiFirstName": "NoGlobal",
        "PiLastName": "Person",
        "PiEmail": "nopi@example.edu",
        "NsfStatusCode": "AC",
        "ResourceList": [RESOURCE],
    })


def gen_unknown_packet_type():
    """Packet with an unrecognized type — should hit NoOpHandler."""
    return make_packet("request_something_unknown", {"SomeField": "SomeValue"})


def gen_empty_body():
    return make_packet("request_project_create", {})


# ----- dev_email scripted scenario -----

DEV_USER_GID = "100001"
DEV_MEMBER_PROJECTS = [
    ("DEV-PROJ-002", "Climate Modeling Group", "Alice", "Smith", "alice.smith@bogus.example.edu", "100002", "CoPI"),
    ("DEV-PROJ-003", "Particle Physics Sim",   "Bob",   "Johnson", "bob.johnson@bogus.example.edu", "100003", "Allocation Manager"),
    ("DEV-PROJ-004", "Genomics Pipeline",      "Carol", "Williams", "carol.williams@bogus.example.edu", "100004", "User"),
]


def gen_dev_email_scenario():
    if not DEV_EMAIL:
        app.logger.warning("DEV_EMAIL is not set; dev_email scenario emits no packets")
        return []
    packets = []
    packets.append(make_packet("request_project_create", {
        "GrantNumber": "DEV-PROJ-001",
        "PfosNumber": "PFOS-DEV-PROJ-001",
        "ProjectTitle": "Dev's Own Project",
        "PiGlobalID": DEV_USER_GID,
        "PiFirstName": "Dev",
        "PiLastName": "User",
        "PiEmail": DEV_EMAIL,
        "PiOrganization": "Dev Lab",
        "PiOrgCode": "DEV",
        "NsfStatusCode": "AC",
        "PiDnList": ["/C=US/O=Dev Lab/CN=Dev User"],
        "ServiceUnitsAllocated": "100000",
        "StartDate": "2026-01-01",
        "EndDate": "2026-12-31",
        "ResourceList": [RESOURCE],
        "RecordID": f"XRAS-{random.randint(100000, 999999)}-{RESOURCE}",
        "AllocationType": "new",
    }))
    for grant, title, pi_first, pi_last, pi_email, pi_gid, dev_role in DEV_MEMBER_PROJECTS:
        packets.append(make_packet("request_project_create", {
            "GrantNumber": grant,
            "PfosNumber": f"PFOS-{grant}",
            "ProjectTitle": title,
            "PiGlobalID": pi_gid,
            "PiFirstName": pi_first,
            "PiLastName": pi_last,
            "PiEmail": pi_email,
            "PiOrganization": "Bogus Lab",
            "PiOrgCode": "BOGUS",
            "NsfStatusCode": "AC",
            "PiDnList": [f"/C=US/O=Bogus Lab/CN={pi_first} {pi_last}"],
            "ServiceUnitsAllocated": "50000",
            "StartDate": "2026-01-01",
            "EndDate": "2026-12-31",
            "ResourceList": [RESOURCE],
            "RecordID": f"XRAS-{random.randint(100000, 999999)}-{RESOURCE}",
            "AllocationType": "new",
        }))
        packets.append(make_packet("request_account_create", {
            "ProjectID": f"PRJ-{grant}",
            "GrantNumber": grant,
            "UserPersonID": f"person-{DEV_USER_GID}-{grant}",
            "UserGlobalID": DEV_USER_GID,
            "UserFirstName": "Dev",
            "UserLastName": "User",
            "UserEmail": DEV_EMAIL,
            "UserOrganization": "Dev Lab",
            "UserOrgCode": "DEV",
            "NsfStatusCode": "AC",
            "UserDnList": ["/C=US/O=Dev Lab/CN=Dev User"],
            "UserRole": dev_role,
            "ResourceList": [RESOURCE],
        }))
    return packets


# Scenario mix

SUCCESS_GENERATORS = [
    (gen_valid_project_create, 2),
    (gen_valid_account_create, 2),
    (gen_valid_user_modify, 1),
    (gen_valid_user_modify_delete, 1),
    (gen_valid_data_account_create, 1),
    (gen_valid_data_project_create, 1),
    (gen_valid_project_inactivate, 1),
    (gen_valid_project_reactivate, 1),
    (gen_valid_account_inactivate, 1),
    (gen_valid_account_reactivate, 1),
    (gen_valid_person_merge, 1),
    (gen_inform_transaction_complete, 1),
]

FAILURE_GENERATORS = [
    (gen_missing_global_id, 2),
    (gen_missing_grant_number, 1),
    (gen_missing_pi_global_id, 1),
    (gen_unknown_packet_type, 1),
    (gen_empty_body, 1),
]


def generate_batch(success_count=6, failure_count=4):
    """Mixed batch of success and failure packets."""
    packets = []
    success_pool = []
    for gen, weight in SUCCESS_GENERATORS:
        success_pool.extend([gen] * weight)
    failure_pool = []
    for gen, weight in FAILURE_GENERATORS:
        failure_pool.extend([gen] * weight)
    for _ in range(success_count):
        packets.append(random.choice(success_pool)())
    for _ in range(failure_count):
        packets.append(random.choice(failure_pool)())
    random.shuffle(packets)
    return packets


def generate_all_handlers_once():
    """One packet per handler type. Useful for verifying every handler runs.

    For request_person_merge to actually exercise the merge path (rather than
    erroring on missing users), the scenario pre-creates two users via
    request_account_create with deterministic UserGlobalIDs before emitting
    the merge. Same trick for data_account_create / data_project_create:
    a prior request_account_create establishes the user that the DN-pass
    handler will look up by GlobalID."""
    primary_gid = f"merge-primary-{random.randint(100000, 999999)}"
    secondary_gid = f"merge-secondary-{random.randint(100000, 999999)}"
    data_user_gid = f"data-user-{random.randint(100000, 999999)}"
    data_pi_gid = f"data-pi-{random.randint(100000, 999999)}"

    # Account packets join this project, so they resolve instead of failing.
    project = gen_valid_project_create()
    grant = project["body"]["GrantNumber"]

    def account_create_with_gid(gid):
        return make_packet("request_account_create", {
            "ProjectID": f"__GRANT__{grant}",
            "GrantNumber": grant,
            "UserPersonID": f"person-{uuid.uuid4().hex[:8]}",
            "UserGlobalID": gid,
            "UserFirstName": "Test",
            "UserLastName": "User",
            "UserEmail": f"{gid}@example.edu",
            "UserOrganization": "Mock Institute",
            "UserOrgCode": "MI",
            "NsfStatusCode": "AC",
            "UserDnList": [],
            "ResourceList": [RESOURCE],
        })

    return [
        project,
        # Set up: create the users that downstream handlers need.
        account_create_with_gid(primary_gid),
        account_create_with_gid(secondary_gid),
        account_create_with_gid(data_user_gid),
        account_create_with_gid(data_pi_gid),
        # One packet per handler type:
        gen_valid_account_create(grant),
        gen_valid_user_modify(),
        gen_valid_user_modify_delete(),
        make_packet("data_account_create", {
            "ProjectID": f"PRJ-MOCK{random.randint(1000, 9999)}",
            "PersonID": f"person-{uuid.uuid4().hex[:8]}",
            "GlobalID": data_user_gid,
            "DnList": [f"/C=US/O=Mock/CN=User {data_user_gid}"],
        }),
        make_packet("data_project_create", {
            "ProjectID": f"PRJ-MOCK{random.randint(1000, 9999)}",
            "PersonID": f"person-{uuid.uuid4().hex[:8]}",
            "GlobalID": data_pi_gid,
            "DnList": [f"/C=US/O=Mock/CN=PI {data_pi_gid}"],
        }),
        gen_valid_project_inactivate(),
        gen_valid_project_reactivate(),
        gen_valid_account_inactivate(),
        gen_valid_account_reactivate(),
        make_packet("request_person_merge", {
            "KeepGlobalID": primary_gid,
            "KeepPersonID": f"person-keep-{uuid.uuid4().hex[:8]}",
            "DeleteGlobalID": secondary_gid,
            "DeletePersonID": f"person-delete-{uuid.uuid4().hex[:8]}",
            "MergeReason": "all_handlers test scenario",
        }),
        gen_inform_transaction_complete(),
    ]


# Deterministic baseline scenario. Skips handlers that need a Custos UUID
# (request_account_create, the inactivate/reactivate handlers).

def gen_baseline_scenario():
    return [
        make_packet("request_project_create", {
            "GrantNumber": "BL-001",
            "PfosNumber": "PFOS-BL-001",
            "ProjectTitle": "Baseline Project 1",
            "PiGlobalID": "bl-pi-001",
            "PiFirstName": "Pat",
            "PiLastName": "First",
            "PiEmail": "pat.first@baseline.example.edu",
            "PiOrganization": "Baseline Org",
            "PiOrgCode": "BASELINE",
            "NsfStatusCode": "AC",
            "PiDnList": ["/C=US/O=Baseline Org/CN=Pat First"],
            "ServiceUnitsAllocated": "10000",
            "StartDate": "2026-01-01",
            "EndDate": "2026-12-31",
            "ResourceList": ["baseline-cluster.example.edu"],
            "RecordID": "XRAS-100001-baseline-cluster.example.edu",
            "AllocationType": "new",
        }),
        make_packet("request_project_create", {
            "GrantNumber": "BL-002",
            "PfosNumber": "PFOS-BL-002",
            "ProjectTitle": "Baseline Project 2",
            "PiGlobalID": "bl-pi-002",
            "PiFirstName": "Sam",
            "PiLastName": "Second",
            "PiEmail": "sam.second@baseline.example.edu",
            "PiOrganization": "Baseline Org",
            "PiOrgCode": "BASELINE",
            "NsfStatusCode": "AC",
            "PiDnList": [],
            "ServiceUnitsAllocated": "20000",
            "StartDate": "2026-01-01",
            "EndDate": "2026-12-31",
            "ResourceList": ["baseline-cluster.example.edu"],
            "RecordID": "XRAS-100002-baseline-cluster.example.edu",
            "AllocationType": "new",
        }),
        # Re-delivery of BL-001 as a supplement; writes a compute_allocation_diffs row.
        make_packet("request_project_create", {
            "GrantNumber": "BL-001",
            "PfosNumber": "PFOS-BL-001",
            "ProjectTitle": "Baseline Project 1",
            "PiGlobalID": "bl-pi-001",
            "PiFirstName": "Pat",
            "PiLastName": "First",
            "PiEmail": "pat.first@baseline.example.edu",
            "PiOrganization": "Baseline Org",
            "PiOrgCode": "BASELINE",
            "NsfStatusCode": "AC",
            "ServiceUnitsAllocated": "5000",
            "StartDate": "2026-01-01",
            "EndDate": "2026-12-31",
            "ResourceList": ["baseline-cluster.example.edu"],
            "RecordID": "XRAS-100003-baseline-cluster.example.edu",
            "AllocationType": "supplement",
        }),
        make_packet("data_project_create", {
            "ProjectID": "BL-001",
            "PersonID": "bl-pi-001-person",
            "GlobalID": "bl-pi-001",
            "DnList": [
                "/C=US/O=Baseline Org/CN=Pat First Extra",
                "/DC=EDU/CN=patfirst",
            ],
        }),
        make_packet("data_account_create", {
            "ProjectID": "BL-002",
            "PersonID": "bl-pi-002-person",
            "GlobalID": "bl-pi-002",
            "DnList": [
                "/C=US/O=Baseline Org/CN=Sam Second",
            ],
        }),
        make_packet("request_user_modify", {
            "ActionType": "replace",
            "ProjectID": "BL-001",
            "PersonID": "bl-pi-001-person",
            "UserPersonID": "bl-pi-001-user",
            "UserGlobalID": "bl-pi-001",
            "UserFirstName": "Pat",
            "UserLastName": "Madison",
            "UserEmail": "pat.madison@baseline.example.edu",
            "UserOrganization": "Baseline Org",
            "UserOrgCode": "BASELINE",
            "NsfStatusCode": "AC",
        }),
        make_packet("request_person_merge", {
            "KeepGlobalID": "bl-pi-001",
            "KeepPersonID": "bl-keep-person",
            "DeleteGlobalID": "bl-pi-002",
            "DeletePersonID": "bl-delete-person",
            "MergeReason": "Duplicate person records",
        }),
        # Remove one of the survivor's DNs via the delete ActionType.
        make_packet("request_user_modify", {
            "ActionType": "delete",
            "PersonID": "bl-pi-001-person",
            "UserGlobalID": "bl-pi-001",
            "DnList": [
                "/DC=EDU/CN=patfirst",
            ],
        }),
        # request_account_create packets. ProjectID is a placeholder filled
        # in from the matching notify_project_create reply. PI memberships
        # come from request_project_create; these cover the non-PI roles.

        # BL-001 CO_PI
        make_packet("request_account_create", {
            "ProjectID": "__GRANT__BL-001",
            "GrantNumber": "BL-001",
            "UserPersonID": "bl-copi-001-person",
            "UserGlobalID": "bl-copi-001",
            "UserFirstName": "Casey",
            "UserLastName": "Collaborator",
            "UserEmail": "casey.collab@baseline.example.edu",
            "UserOrganization": "Baseline Org",
            "UserOrgCode": "BASELINE",
            "NsfStatusCode": "AC",
            "UserDnList": ["/C=US/O=Baseline Org/CN=Casey Collaborator"],
            "UserRole": "CO_PI",
            "ResourceList": ["baseline-cluster.example.edu"],
        }),
        # BL-001 MEMBER
        make_packet("request_account_create", {
            "ProjectID": "__GRANT__BL-001",
            "GrantNumber": "BL-001",
            "UserPersonID": "bl-user-001-person",
            "UserGlobalID": "bl-user-001",
            "UserFirstName": "Riley",
            "UserLastName": "Researcher",
            "UserEmail": "riley.research@baseline.example.edu",
            "UserOrganization": "Baseline Org",
            "UserOrgCode": "BASELINE",
            "NsfStatusCode": "AC",
            "UserDnList": ["/C=US/O=Baseline Org/CN=Riley Researcher"],
            "UserRole": "MEMBER",
            "ResourceList": ["baseline-cluster.example.edu"],
        }),
        # BL-002 ALLOCATION_MANAGER
        make_packet("request_account_create", {
            "ProjectID": "__GRANT__BL-002",
            "GrantNumber": "BL-002",
            "UserPersonID": "bl-mgr-002-person",
            "UserGlobalID": "bl-mgr-002",
            "UserFirstName": "Morgan",
            "UserLastName": "Manager",
            "UserEmail": "morgan.manager@baseline.example.edu",
            "UserOrganization": "Baseline Org",
            "UserOrgCode": "BASELINE",
            "NsfStatusCode": "AC",
            "UserDnList": ["/C=US/O=Baseline Org/CN=Morgan Manager"],
            "UserRole": "ALLOCATION_MANAGER",
            "ResourceList": ["baseline-cluster.example.edu"],
        }),
        make_packet("inform_transaction_complete", {
            "StatusCode": "Success",
            "Message": "Baseline complete",
            "DetailCode": "1",
        }),
    ]


# ----- Configurations read from scenarios/<name>.json -----

def load_site():
    # people.json holds real people
    path = SCENARIOS_DIR / "people.json"
    if not path.is_file():
        path = SCENARIOS_DIR / "people.example.json"
    return json.loads(path.read_text())


def person_fields(prefix, key, site):
    """The person's fields as ACCESS sends them, prefixed Pi or User. The
    optional ones come from the person's entry in people.json."""
    person = site["people"][key]
    fields = {
        f"{prefix}GlobalID": person.get("global_id", f"e2e-{key}"),
        f"{prefix}FirstName": person["first"],
        f"{prefix}LastName": person["last"],
        f"{prefix}Email": person["email"],
        f"{prefix}Organization": site["org"],
        f"{prefix}OrgCode": site["org_code"],
        "NsfStatusCode": person.get("nsf_status", "AC"),
    }
    for key_in_file, field in [
        ("phone", "BusinessPhoneNumber"),
        ("address", "StreetAddress"),
        ("address2", "StreetAddress2"),
        ("city", "City"),
        ("zip", "Zip"),
        ("country", "Country"),
        ("dn_list", "DnList"),
        ("requested_logins", "RequestedLoginList"),
    ]:
        if key_in_file in person:
            fields[f"{prefix}{field}"] = person[key_in_file]
    if "degree" in person:
        fields["AcademicDegree"] = [{"Field": person["degree"]["field"], "Degree": person["degree"]["degree"]}]
    if "site_person_ids" in person:
        fields["SitePersonId"] = [{"Site": s["site"], "PersonID": s["person_id"]} for s in person["site_person_ids"]]
    return fields


def gen_from_file(name):
    config = json.loads((SCENARIOS_DIR / f"{name}.json").read_text())
    site = load_site()
    start = date.today()
    packets = []
    for project in config.get("projects", []):
        grant = project["grant"]
        # A project can name its own resource, the way ACCESS names the whole
        # cluster resource rather than a partition.
        resource = project.get("resource", site["resource"])
        packets.append(make_packet("request_project_create", {
            "GrantNumber": grant,
            "ChargeNumber": grant,
            "ProposalNumber": grant,
            "PfosNumber": f"PFOS-{grant}",
            "ProjectTitle": project["title"],
            "Abstract": project.get("abstract", project["title"]),
            "ServiceUnitsAllocated": f"{project['su']}.0",
            "StartDate": start.isoformat(),
            "EndDate": (start + timedelta(days=365)).isoformat(),
            "ResourceList": [resource],
            "AllocatedResource": resource,
            "RecordID": f"XRAS-{random.randint(100000, 999999)}-{resource}",
            "RecordIdentity": {"RecordID": f"rpc.{random.randint(100000, 999999)}"},
            "Sfos": [{"Number": "0"}],
            "AllocationType": project.get("allocation_type", "new"),
            "RequestType": "new",
            "GrantType": "Research",
            "BoardType": "Explore",
            **person_fields("Pi", project["pi"], site),
        }))
        for key, role in project.get("users", {}).items():
            packets.append(make_packet("request_account_create", {
                "ProjectID": f"__GRANT__{grant}",
                "GrantNumber": grant,
                "UserPersonID": f"e2e-{key}-person",
                "UserRole": role,
                "ResourceList": [resource],
                **person_fields("User", key, site),
            }))
    for merge in config.get("merges", []):
        packets.append(make_packet("request_person_merge", {
            "KeepGlobalID": f"e2e-{merge['keep']}",
            "KeepPersonID": f"e2e-{merge['keep']}-person",
            "DeleteGlobalID": f"e2e-{merge['retire']}",
            "DeletePersonID": f"e2e-{merge['retire']}-person",
            "MergeReason": "Duplicate person records",
        }))
    return packets


def file_scenarios():
    return sorted(p.stem for p in SCENARIOS_DIR.glob("*.json") if not p.stem.startswith("people"))


# ----- API endpoints -----

@app.route("/packets/<site>", methods=["GET"])
def get_packets(site):
    if not pending_packets:
        return jsonify([])
    ready, holdback = [], []
    for pkt in pending_packets:
        pid = pkt.get("body", {}).get("ProjectID", "")
        if isinstance(pid, str) and pid.startswith("__GRANT__"):
            gn = pid[len("__GRANT__"):]
            resolved = grant_to_project_id.get(gn)
            if resolved:
                pkt["body"]["ProjectID"] = resolved
                ready.append(pkt)
            else:
                holdback.append(pkt)
        else:
            ready.append(pkt)
    pending_packets[:] = holdback
    if not ready:
        return jsonify([])
    stats["fetched"] += len(ready)
    app.logger.info(f"Serving {len(ready)} packets to site {site}")
    return jsonify(ready)


@app.route("/packets/<site>/<int:packet_rec_id>/reply", methods=["POST"])
def reply_to_packet(site, packet_rec_id):
    payload = request.get_json(silent=True) or {}
    replied_packets[packet_rec_id] = payload
    stats["replied"] += 1
    # Capture the Custos UUID from notify_project_create so the holdback
    # packets carrying "__GRANT__<GN>" can resolve.
    if payload.get("type") == "notify_project_create":
        body = payload.get("body", {}) or {}
        gn = body.get("GrantNumber")
        pid = body.get("ProjectID")
        if gn and pid:
            grant_to_project_id[gn] = pid
            app.logger.info(f"Captured GrantNumber {gn} -> ProjectID {pid}")
    return jsonify({"message": "Reply accepted"}), 200


@app.route("/test/<site>/reset", methods=["POST"])
def reset(site):
    pending_packets.clear()
    replied_packets.clear()
    grant_to_project_id.clear()
    stats["created"] = 0
    stats["fetched"] = 0
    stats["replied"] = 0
    app.logger.info(f"Reset state for site {site}")
    return jsonify({"message": f"Reset site data for {site}", "result": None})


@app.route("/test/<site>/scenarios", methods=["POST"])
def create_scenario(site):
    scenario_type = request.args.get("type", "mixed")
    if scenario_type == "mixed":
        packets = generate_batch(success_count=6, failure_count=4)
    elif scenario_type == "failures_only":
        packets = generate_batch(success_count=0, failure_count=8)
    elif scenario_type == "success_only":
        packets = generate_batch(success_count=8, failure_count=0)
    elif scenario_type == "heavy":
        packets = generate_batch(success_count=15, failure_count=10)
    elif scenario_type == "all_handlers":
        packets = generate_all_handlers_once()
    elif scenario_type == "dev_email":
        packets = gen_dev_email_scenario()
    elif scenario_type == "baseline":
        packets = gen_baseline_scenario()
    elif scenario_type in file_scenarios():
        packets = gen_from_file(scenario_type)
    else:
        packets = generate_batch(success_count=3, failure_count=2)
    pending_packets.extend(packets)
    stats["created"] += len(packets)
    app.logger.info(f"Created {len(packets)} packets ({scenario_type}) for site {site}")
    return jsonify({"message": "Test scenario initiated", "result": None})


# The connector's health check reads the base URL.
@app.route("/", methods=["GET"])
def root():
    return jsonify({"status": "ok"})


@app.route("/stats", methods=["GET"])
def get_stats():
    return jsonify({"pending": len(pending_packets), "replied": len(replied_packets), "stats": stats})


if __name__ == "__main__":
    print("Mock AMIE Server starting on http://localhost:8180")
    print("Point your connector at: AMIE_BASE_URL=http://localhost:8180")
    print()
    print("Scenario types:")
    print("  POST /test/{site}/scenarios?type=mixed          — 6 success + 4 failure")
    print("  POST /test/{site}/scenarios?type=failures_only  — 8 failures")
    print("  POST /test/{site}/scenarios?type=success_only   — 8 successes")
    print("  POST /test/{site}/scenarios?type=heavy          — 15 success + 10 failure")
    print("  POST /test/{site}/scenarios?type=all_handlers   — one packet per handler type")
    print("  POST /test/{site}/scenarios?type=dev_email      — scripted dev_email scenario")
    for name in file_scenarios():
        print(f"  POST /test/{{site}}/scenarios?type={name}")
    print()
    if DEV_EMAIL:
        print(f"DEV_EMAIL injection enabled: {DEV_EMAIL}")
    else:
        print("DEV_EMAIL unset; dev_email scenario will be empty")
    print()
    # The mock has no auth, so it listens on loopback unless MOCK_AMIE_HOST says otherwise.
    app.run(host=os.getenv("MOCK_AMIE_HOST", "127.0.0.1"), port=8180, debug=False)
