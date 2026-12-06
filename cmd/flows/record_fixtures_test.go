// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package flows

// The fixtures below are documents from globus-sdk 4.10.0
// testing/data/flows: TWO_HOP_TRANSFER_FLOW_DOC (flowShowDoc, and with an
// authentication_policy_id added, flowCreateDoc), update_flow (flowUpdateDoc),
// delete_flow (flowDeleteDoc), RUN (runShowDoc) and RUN_WITH_FLOW_DESCRIPTION
// (runShowDescDoc) from get_run, TWO_HOP_TRANSFER_RUN (twoHopRunDoc),
// cancel_run (runCancelDoc) and delete_run (runDeleteDoc), with fixed values
// for the IDs the fixtures generate with uuid1().
//
// Each *Record is the text the Python CLI 3.45.0 prints for the document:
// its RecordPrinter over flow_format_fields or flow_run_format_fields (for
// flowDeleteRecord, after the Deleted field of flows delete), with Auth
// knowing the identities of recordIdentities, and TZ=America/Chicago. Each
// *JSON is its JsonPrinter output, json.dumps(data, indent=2,
// sort_keys=True). dateCases maps strings to what the Python CLI's Date
// formatter prints for them, with TZ=America/Chicago.

const (
	flowShowDoc    = `{"id": "24bc4997-b483-4c25-a19c-64b0afc00743", "definition": {"States": {"Transfer1": {"Next": "Transfer2", "Type": "Action", "Comment": "Initial Transfer from Campus to DMZ", "ActionUrl": "https://actions.globus.org/transfer/transfer", "Parameters": {"transfer_items": [{"recursive": true, "source_path.$": "$.source_path", "destination_path.$": "$.staging_path"}], "source_endpoint_id.$": "$.source_endpoint_id", "destination_endpoint_id.$": "$.staging_endpoint_id"}, "ResultPath": "$.Transfer1Result", "ActionScope": "https://auth.globus.org/scopes/actions.globus.org/transfer/transfer"}, "Transfer2": {"End": true, "Type": "Action", "Comment": "Transfer from DMZ to dataset repository", "ActionUrl": "https://actions.globus.org/transfer/transfer", "Parameters": {"transfer_items": [{"recursive": true, "source_path.$": "$.staging_path", "destination_path.$": "$.destination_path"}], "source_endpoint_id.$": "$.staging_endpoint_id", "destination_endpoint_id.$": "$.destination_endpoint_id"}, "ResultPath": "$.Transfer2Result", "ActionScope": "https://auth.globus.org/scopes/actions.globus.org/transfer/transfer"}}, "Comment": "Two step transfer", "StartAt": "Transfer1"}, "input_schema": {"type": "object", "required": ["source_endpoint_id", "source_path", "staging_endpoint_id", "staging_path", "destination_endpoint_id", "destination_path"], "properties": {"source_path": {"type": "string"}, "staging_path": {"type": "string"}, "destination_path": {"type": "string"}, "source_endpoint_id": {"type": "string"}, "staging_endpoint_id": {"type": "string"}, "destination_endpoint_id": {"type": "string"}}, "additionalProperties": false}, "globus_auth_scope": "https://auth.globus.org/scopes/24bc4997-b483-4c25-a19c-64b0afc00743/flow_24bc4997_b483_4c25_a19c_64b0afc00743_user", "synchronous": false, "log_supported": true, "types": ["Action"], "api_version": "1.0", "title": "Multi Step Transfer", "subtitle": "", "description": "", "keywords": ["two", "hop", "transfer"], "principal_urn": "urn:globus:auth:identity:24bc4997-b483-4c25-a19c-64b0afc00743", "globus_auth_username": "24bc4997-b483-4c25-a19c-64b0afc00743@clients.auth.globus.org", "created_at": "2020-09-01T17:59:20.711845+00:00", "updated_at": "2020-09-01T17:59:20.711845+00:00", "user_role": "flow_starter", "created_by": "urn:globus:auth:identity:b44bddda-d274-11e5-978a-9f15789a8150", "visible_to": [], "runnable_by": [], "administered_by": [], "action_url": "https://flows.globus.org/flows/24bc4997-b483-4c25-a19c-64b0afc00743", "flow_url": "https://flows.globus.org/flows/24bc4997-b483-4c25-a19c-64b0afc00743", "flow_owner": "urn:globus:auth:identity:b44bddda-d274-11e5-978a-9f15789a8150", "flow_viewers": ["public", "urn:globus:auth:identity:51abb9ce-6e05-4ab1-9a09-9c524313827c"], "flow_starters": ["all_authenticated_users", "urn:globus:auth:identity:d0a15d1b-28f5-42de-9463-b8b6540421b6"], "flow_administrators": ["urn:globus:auth:identity:05d29dab-bd26-4510-9290-468972e8ac01"], "run_managers": ["urn:globus:auth:identity:9a1b3c5e-0000-4000-8000-000000000004"], "run_monitors": ["urn:globus:auth:identity:9a1b3c5e-0000-4000-8000-000000000005"]}`
	flowShowRecord = `Flow ID:                  24bc4997-b483-4c25-a19c-64b0afc00743
Title:                    Multi Step Transfer
Subtitle:                 
Description:              
Keywords:                 two, hop, transfer
Owner:                    flowowner@globus.org
High Assurance:           False
Authentication Policy ID: None
Subscription ID:          None
Created At:               2020-09-01 12:59:20
Updated At:               2020-09-01 12:59:20
Administrators:           admin@globus.org
Viewers:                  public, viewer@globus.org
Starters:                 all_authenticated_users, d0a15d1b-28f5-42de-9463-b8b6540421b6
Run Managers:             runmanager@globus.org
Run Monitors:             9a1b3c5e-0000-4000-8000-000000000005
`
	flowShowJSON = `{
  "action_url": "https://flows.globus.org/flows/24bc4997-b483-4c25-a19c-64b0afc00743",
  "administered_by": [],
  "api_version": "1.0",
  "created_at": "2020-09-01T17:59:20.711845+00:00",
  "created_by": "urn:globus:auth:identity:b44bddda-d274-11e5-978a-9f15789a8150",
  "definition": {
    "Comment": "Two step transfer",
    "StartAt": "Transfer1",
    "States": {
      "Transfer1": {
        "ActionScope": "https://auth.globus.org/scopes/actions.globus.org/transfer/transfer",
        "ActionUrl": "https://actions.globus.org/transfer/transfer",
        "Comment": "Initial Transfer from Campus to DMZ",
        "Next": "Transfer2",
        "Parameters": {
          "destination_endpoint_id.$": "$.staging_endpoint_id",
          "source_endpoint_id.$": "$.source_endpoint_id",
          "transfer_items": [
            {
              "destination_path.$": "$.staging_path",
              "recursive": true,
              "source_path.$": "$.source_path"
            }
          ]
        },
        "ResultPath": "$.Transfer1Result",
        "Type": "Action"
      },
      "Transfer2": {
        "ActionScope": "https://auth.globus.org/scopes/actions.globus.org/transfer/transfer",
        "ActionUrl": "https://actions.globus.org/transfer/transfer",
        "Comment": "Transfer from DMZ to dataset repository",
        "End": true,
        "Parameters": {
          "destination_endpoint_id.$": "$.destination_endpoint_id",
          "source_endpoint_id.$": "$.staging_endpoint_id",
          "transfer_items": [
            {
              "destination_path.$": "$.destination_path",
              "recursive": true,
              "source_path.$": "$.staging_path"
            }
          ]
        },
        "ResultPath": "$.Transfer2Result",
        "Type": "Action"
      }
    }
  },
  "description": "",
  "flow_administrators": [
    "urn:globus:auth:identity:05d29dab-bd26-4510-9290-468972e8ac01"
  ],
  "flow_owner": "urn:globus:auth:identity:b44bddda-d274-11e5-978a-9f15789a8150",
  "flow_starters": [
    "all_authenticated_users",
    "urn:globus:auth:identity:d0a15d1b-28f5-42de-9463-b8b6540421b6"
  ],
  "flow_url": "https://flows.globus.org/flows/24bc4997-b483-4c25-a19c-64b0afc00743",
  "flow_viewers": [
    "public",
    "urn:globus:auth:identity:51abb9ce-6e05-4ab1-9a09-9c524313827c"
  ],
  "globus_auth_scope": "https://auth.globus.org/scopes/24bc4997-b483-4c25-a19c-64b0afc00743/flow_24bc4997_b483_4c25_a19c_64b0afc00743_user",
  "globus_auth_username": "24bc4997-b483-4c25-a19c-64b0afc00743@clients.auth.globus.org",
  "id": "24bc4997-b483-4c25-a19c-64b0afc00743",
  "input_schema": {
    "additionalProperties": false,
    "properties": {
      "destination_endpoint_id": {
        "type": "string"
      },
      "destination_path": {
        "type": "string"
      },
      "source_endpoint_id": {
        "type": "string"
      },
      "source_path": {
        "type": "string"
      },
      "staging_endpoint_id": {
        "type": "string"
      },
      "staging_path": {
        "type": "string"
      }
    },
    "required": [
      "source_endpoint_id",
      "source_path",
      "staging_endpoint_id",
      "staging_path",
      "destination_endpoint_id",
      "destination_path"
    ],
    "type": "object"
  },
  "keywords": [
    "two",
    "hop",
    "transfer"
  ],
  "log_supported": true,
  "principal_urn": "urn:globus:auth:identity:24bc4997-b483-4c25-a19c-64b0afc00743",
  "run_managers": [
    "urn:globus:auth:identity:9a1b3c5e-0000-4000-8000-000000000004"
  ],
  "run_monitors": [
    "urn:globus:auth:identity:9a1b3c5e-0000-4000-8000-000000000005"
  ],
  "runnable_by": [],
  "subtitle": "",
  "synchronous": false,
  "title": "Multi Step Transfer",
  "types": [
    "Action"
  ],
  "updated_at": "2020-09-01T17:59:20.711845+00:00",
  "user_role": "flow_starter",
  "visible_to": []
}
`

	flowCreateDoc    = `{"id": "24bc4997-b483-4c25-a19c-64b0afc00743", "definition": {"States": {"Transfer1": {"Next": "Transfer2", "Type": "Action", "Comment": "Initial Transfer from Campus to DMZ", "ActionUrl": "https://actions.globus.org/transfer/transfer", "Parameters": {"transfer_items": [{"recursive": true, "source_path.$": "$.source_path", "destination_path.$": "$.staging_path"}], "source_endpoint_id.$": "$.source_endpoint_id", "destination_endpoint_id.$": "$.staging_endpoint_id"}, "ResultPath": "$.Transfer1Result", "ActionScope": "https://auth.globus.org/scopes/actions.globus.org/transfer/transfer"}, "Transfer2": {"End": true, "Type": "Action", "Comment": "Transfer from DMZ to dataset repository", "ActionUrl": "https://actions.globus.org/transfer/transfer", "Parameters": {"transfer_items": [{"recursive": true, "source_path.$": "$.staging_path", "destination_path.$": "$.destination_path"}], "source_endpoint_id.$": "$.staging_endpoint_id", "destination_endpoint_id.$": "$.destination_endpoint_id"}, "ResultPath": "$.Transfer2Result", "ActionScope": "https://auth.globus.org/scopes/actions.globus.org/transfer/transfer"}}, "Comment": "Two step transfer", "StartAt": "Transfer1"}, "input_schema": {"type": "object", "required": ["source_endpoint_id", "source_path", "staging_endpoint_id", "staging_path", "destination_endpoint_id", "destination_path"], "properties": {"source_path": {"type": "string"}, "staging_path": {"type": "string"}, "destination_path": {"type": "string"}, "source_endpoint_id": {"type": "string"}, "staging_endpoint_id": {"type": "string"}, "destination_endpoint_id": {"type": "string"}}, "additionalProperties": false}, "globus_auth_scope": "https://auth.globus.org/scopes/24bc4997-b483-4c25-a19c-64b0afc00743/flow_24bc4997_b483_4c25_a19c_64b0afc00743_user", "synchronous": false, "log_supported": true, "types": ["Action"], "api_version": "1.0", "title": "Multi Step Transfer", "subtitle": "", "description": "", "keywords": ["two", "hop", "transfer"], "principal_urn": "urn:globus:auth:identity:24bc4997-b483-4c25-a19c-64b0afc00743", "globus_auth_username": "24bc4997-b483-4c25-a19c-64b0afc00743@clients.auth.globus.org", "created_at": "2020-09-01T17:59:20.711845+00:00", "updated_at": "2020-09-01T17:59:20.711845+00:00", "user_role": "flow_starter", "created_by": "urn:globus:auth:identity:b44bddda-d274-11e5-978a-9f15789a8150", "visible_to": [], "runnable_by": [], "administered_by": [], "action_url": "https://flows.globus.org/flows/24bc4997-b483-4c25-a19c-64b0afc00743", "flow_url": "https://flows.globus.org/flows/24bc4997-b483-4c25-a19c-64b0afc00743", "flow_owner": "urn:globus:auth:identity:b44bddda-d274-11e5-978a-9f15789a8150", "flow_viewers": ["public", "urn:globus:auth:identity:51abb9ce-6e05-4ab1-9a09-9c524313827c"], "flow_starters": ["all_authenticated_users", "urn:globus:auth:identity:d0a15d1b-28f5-42de-9463-b8b6540421b6"], "flow_administrators": ["urn:globus:auth:identity:05d29dab-bd26-4510-9290-468972e8ac01"], "run_managers": ["urn:globus:auth:identity:9a1b3c5e-0000-4000-8000-000000000004"], "run_monitors": ["urn:globus:auth:identity:9a1b3c5e-0000-4000-8000-000000000005"], "authentication_policy_id": "7c1f5a4e-9b1d-4e6a-8f0c-2d3b4a5c6d7e"}`
	flowCreateRecord = `Flow ID:                  24bc4997-b483-4c25-a19c-64b0afc00743
Title:                    Multi Step Transfer
Subtitle:                 
Description:              
Keywords:                 two, hop, transfer
Owner:                    flowowner@globus.org
High Assurance:           True
Authentication Policy ID: 7c1f5a4e-9b1d-4e6a-8f0c-2d3b4a5c6d7e
Subscription ID:          None
Created At:               2020-09-01 12:59:20
Updated At:               2020-09-01 12:59:20
Administrators:           admin@globus.org
Viewers:                  public, viewer@globus.org
Starters:                 all_authenticated_users, d0a15d1b-28f5-42de-9463-b8b6540421b6
Run Managers:             runmanager@globus.org
Run Monitors:             9a1b3c5e-0000-4000-8000-000000000005
`

	flowUpdateDoc    = `{"id": "24bc4997-b483-4c25-a19c-64b0afc00743", "definition": {"States": {"Transfer1": {"Next": "Transfer2", "Type": "Action", "Comment": "Initial Transfer from Campus to DMZ", "ActionUrl": "https://actions.globus.org/transfer/transfer", "Parameters": {"transfer_items": [{"recursive": true, "source_path.$": "$.source_path", "destination_path.$": "$.staging_path"}], "source_endpoint_id.$": "$.source_endpoint_id", "destination_endpoint_id.$": "$.staging_endpoint_id"}, "ResultPath": "$.Transfer1Result", "ActionScope": "https://auth.globus.org/scopes/actions.globus.org/transfer/transfer"}, "Transfer2": {"End": true, "Type": "Action", "Comment": "Transfer from DMZ to dataset repository", "ActionUrl": "https://actions.globus.org/transfer/transfer", "Parameters": {"transfer_items": [{"recursive": true, "source_path.$": "$.staging_path", "destination_path.$": "$.destination_path"}], "source_endpoint_id.$": "$.staging_endpoint_id", "destination_endpoint_id.$": "$.destination_endpoint_id"}, "ResultPath": "$.Transfer2Result", "ActionScope": "https://auth.globus.org/scopes/actions.globus.org/transfer/transfer"}}, "Comment": "Two step transfer", "StartAt": "Transfer1"}, "input_schema": {"type": "object", "required": ["source_endpoint_id", "source_path", "staging_endpoint_id", "staging_path", "destination_endpoint_id", "destination_path"], "properties": {"source_path": {"type": "string"}, "staging_path": {"type": "string"}, "destination_path": {"type": "string"}, "source_endpoint_id": {"type": "string"}, "staging_endpoint_id": {"type": "string"}, "destination_endpoint_id": {"type": "string"}}, "additionalProperties": false}, "globus_auth_scope": "https://auth.globus.org/scopes/24bc4997-b483-4c25-a19c-64b0afc00743/flow_24bc4997_b483_4c25_a19c_64b0afc00743_user", "synchronous": false, "log_supported": true, "types": ["Action"], "api_version": "1.0", "title": "Multi Step Transfer", "subtitle": "Specifically, in two steps", "description": "Transfer from source to destination, stopping off at staging", "keywords": ["two", "hop", "transfer"], "principal_urn": "urn:globus:auth:identity:24bc4997-b483-4c25-a19c-64b0afc00743", "globus_auth_username": "24bc4997-b483-4c25-a19c-64b0afc00743@clients.auth.globus.org", "created_at": "2020-09-01T17:59:20.711845+00:00", "updated_at": "2020-09-01T17:59:20.711845+00:00", "user_role": "flow_starter", "created_by": "urn:globus:auth:identity:b44bddda-d274-11e5-978a-9f15789a8150", "visible_to": [], "runnable_by": [], "administered_by": [], "action_url": "https://flows.globus.org/flows/24bc4997-b483-4c25-a19c-64b0afc00743", "flow_url": "https://flows.globus.org/flows/24bc4997-b483-4c25-a19c-64b0afc00743", "flow_owner": "urn:globus:auth:identity:b44bddda-d274-11e5-978a-9f15789a8150", "flow_viewers": ["public", "urn:globus:auth:identity:51abb9ce-6e05-4ab1-9a09-9c524313827c"], "flow_starters": ["all_authenticated_users", "urn:globus:auth:identity:d0a15d1b-28f5-42de-9463-b8b6540421b6"], "flow_administrators": ["urn:globus:auth:identity:05d29dab-bd26-4510-9290-468972e8ac01"], "run_managers": ["urn:globus:auth:identity:9a1b3c5e-0000-4000-8000-000000000004"], "run_monitors": ["urn:globus:auth:identity:9a1b3c5e-0000-4000-8000-000000000005"], "subscription_id": "00000000-3ba7-456e-9df7-fc40028f3331"}`
	flowUpdateRecord = `Flow ID:                  24bc4997-b483-4c25-a19c-64b0afc00743
Title:                    Multi Step Transfer
Subtitle:                 Specifically, in two steps
Description:              Transfer from source to destination, stopping off at staging
Keywords:                 two, hop, transfer
Owner:                    flowowner@globus.org
High Assurance:           False
Authentication Policy ID: None
Subscription ID:          00000000-3ba7-456e-9df7-fc40028f3331
Created At:               2020-09-01 12:59:20
Updated At:               2020-09-01 12:59:20
Administrators:           admin@globus.org
Viewers:                  public, viewer@globus.org
Starters:                 all_authenticated_users, d0a15d1b-28f5-42de-9463-b8b6540421b6
Run Managers:             runmanager@globus.org
Run Monitors:             9a1b3c5e-0000-4000-8000-000000000005
`

	flowDeleteDoc    = `{"DELETED": true, "administered_by": [], "api_version": "1.0", "created_at": "2020-09-01T17:59:20.711845+00:00", "created_by": "urn:globus:auth:identity:b44bddda-d274-11e5-978a-9f15789a8150", "definition": {"States": {"Transfer1": {"Next": "Transfer2", "Type": "Action", "Comment": "Initial Transfer from Campus to DMZ", "ActionUrl": "https://actions.globus.org/transfer/transfer", "Parameters": {"transfer_items": [{"recursive": true, "source_path.$": "$.source_path", "destination_path.$": "$.staging_path"}], "source_endpoint_id.$": "$.source_endpoint_id", "destination_endpoint_id.$": "$.staging_endpoint_id"}, "ResultPath": "$.Transfer1Result", "ActionScope": "https://auth.globus.org/scopes/actions.globus.org/transfer/transfer"}, "Transfer2": {"End": true, "Type": "Action", "Comment": "Transfer from DMZ to dataset repository", "ActionUrl": "https://actions.globus.org/transfer/transfer", "Parameters": {"transfer_items": [{"recursive": true, "source_path.$": "$.staging_path", "destination_path.$": "$.destination_path"}], "source_endpoint_id.$": "$.staging_endpoint_id", "destination_endpoint_id.$": "$.destination_endpoint_id"}, "ResultPath": "$.Transfer2Result", "ActionScope": "https://auth.globus.org/scopes/actions.globus.org/transfer/transfer"}}, "Comment": "Two step transfer", "StartAt": "Transfer1"}, "deleted_at": "2022-10-20T16:44:59.126641+00:00", "description": "", "flow_administrators": [], "flow_owner": "urn:globus:auth:identity:b44bddda-d274-11e5-978a-9f15789a8150", "flow_starters": [], "flow_viewers": [], "globus_auth_scope": "https://auth.globus.org/scopes/24bc4997-b483-4c25-a19c-64b0afc00743/flow_24bc4997_b483_4c25_a19c_64b0afc00743_user", "globus_auth_username": "24bc4997-b483-4c25-a19c-64b0afc00743@clients.auth.globus.org", "id": "24bc4997-b483-4c25-a19c-64b0afc00743", "input_schema": {}, "keywords": [], "log_supported": true, "principal_urn": "urn:globus:auth:identity:24bc4997-b483-4c25-a19c-64b0afc00743", "runnable_by": [], "subtitle": "", "synchronous": false, "title": "Multi Step Transfer", "types": ["Action"], "updated_at": "2022-10-20T16:44:59.021201+00:00", "user_role": "flow_owner", "visible_to": []}`
	flowDeleteRecord = `Deleted:                  True
Flow ID:                  24bc4997-b483-4c25-a19c-64b0afc00743
Title:                    Multi Step Transfer
Subtitle:                 
Description:              
Keywords:                 
Owner:                    flowowner@globus.org
High Assurance:           False
Authentication Policy ID: None
Subscription ID:          None
Created At:               2020-09-01 12:59:20
Updated At:               2022-10-20 11:44:59
Administrators:           
Viewers:                  
Starters:                 
Run Managers:             None
Run Monitors:             None
`

	runShowDoc    = `{"run_id": "1a3b5c7e-0000-4000-8000-0000000000a1", "action_id": "1a3b5c7e-0000-4000-8000-0000000000a1", "completion_time": "2023-04-11T20:01:22.917000+00:00", "created_by": "urn:globus:auth:identity:9a1b3c5e-0000-4000-8000-000000000001", "details": {"code": "FlowSucceeded", "description": "The Flow run reached a successful completion state", "output": {"HelloResult": {"action_id": "6RxDm1JOQnG2", "completion_time": "2023-04-11T20:01:22.340594+00:00", "creator_id": "urn:globus:auth:identity:9a1b3c5e-0000-4000-8000-000000000001", "details": {"Hello": "World", "hello": "foo"}, "display_status": "SUCCEEDED", "label": "My Cool Run", "manage_by": ["urn:globus:auth:identity:9a1b3c5e-0000-4000-8000-000000000002"], "monitor_by": ["urn:globus:groups:id:9a1b3c5e-0000-4000-8000-000000000003"], "release_after": null, "start_time": "2023-04-11T20:01:19.660251+00:00", "state_name": "RunHelloWorld", "status": "SUCCEEDED"}, "input": {"echo_string": "foo", "sleep": 2}}}, "display_status": "SUCCEEDED", "flow_id": "1a3b5c7e-0000-4000-8000-0000000000f1", "flow_last_updated": "2023-04-11T20:00:06.524930+00:00", "flow_title": "My Cool Flow", "label": "My Cool Run", "manage_by": ["urn:globus:auth:identity:9a1b3c5e-0000-4000-8000-000000000002"], "monitor_by": ["urn:globus:groups:id:9a1b3c5e-0000-4000-8000-000000000003"], "run_managers": ["urn:globus:auth:identity:9a1b3c5e-0000-4000-8000-000000000002"], "run_monitors": ["urn:globus:groups:id:9a1b3c5e-0000-4000-8000-000000000003"], "run_owner": "urn:globus:auth:identity:9a1b3c5e-0000-4000-8000-000000000001", "start_time": "2023-04-11T20:01:18.040416+00:00", "status": "SUCCEEDED", "tags": ["cool", "my"], "user_role": "run_owner"}`
	runShowRecord = `Run ID:       1a3b5c7e-0000-4000-8000-0000000000a1
Run Label:    My Cool Run
Run Tags:     cool, my
Status:       SUCCEEDED
Started At:   2023-04-11 15:01:18
Completed At: 2023-04-11 15:01:22
Flow ID:      1a3b5c7e-0000-4000-8000-0000000000f1
Flow Title:   My Cool Flow
Run Owner:    user1@globus.org
Run Managers: 9a1b3c5e-0000-4000-8000-000000000002
Run Monitors: Globus Group (9a1b3c5e-0000-4000-8000-000000000003)
`

	runShowDescDoc    = `{"run_id": "1a3b5c7e-0000-4000-8000-0000000000a1", "action_id": "1a3b5c7e-0000-4000-8000-0000000000a1", "completion_time": "2023-04-11T20:01:22.917000+00:00", "created_by": "urn:globus:auth:identity:9a1b3c5e-0000-4000-8000-000000000001", "details": {"code": "FlowSucceeded", "description": "The Flow run reached a successful completion state", "output": {"HelloResult": {"action_id": "6RxDm1JOQnG2", "completion_time": "2023-04-11T20:01:22.340594+00:00", "creator_id": "urn:globus:auth:identity:9a1b3c5e-0000-4000-8000-000000000001", "details": {"Hello": "World", "hello": "foo"}, "display_status": "SUCCEEDED", "label": "My Cool Run", "manage_by": ["urn:globus:auth:identity:9a1b3c5e-0000-4000-8000-000000000002"], "monitor_by": ["urn:globus:groups:id:9a1b3c5e-0000-4000-8000-000000000003"], "release_after": null, "start_time": "2023-04-11T20:01:19.660251+00:00", "state_name": "RunHelloWorld", "status": "SUCCEEDED"}, "input": {"echo_string": "foo", "sleep": 2}}}, "display_status": "SUCCEEDED", "flow_id": "1a3b5c7e-0000-4000-8000-0000000000f1", "flow_last_updated": "2023-04-11T20:00:06.524930+00:00", "flow_title": "My Cool Flow", "label": "My Cool Run", "manage_by": ["urn:globus:auth:identity:9a1b3c5e-0000-4000-8000-000000000002"], "monitor_by": ["urn:globus:groups:id:9a1b3c5e-0000-4000-8000-000000000003"], "run_managers": ["urn:globus:auth:identity:9a1b3c5e-0000-4000-8000-000000000002"], "run_monitors": ["urn:globus:groups:id:9a1b3c5e-0000-4000-8000-000000000003"], "run_owner": "urn:globus:auth:identity:9a1b3c5e-0000-4000-8000-000000000001", "start_time": "2023-04-11T20:01:18.040416+00:00", "status": "SUCCEEDED", "tags": ["cool", "my"], "user_role": "run_owner", "flow_description": {"created_at": "2023-04-11T20:00:06.524930+00:00", "flow_owner": "urn:globus:auth:identity:9a1b3c5e-0000-4000-8000-000000000001", "created_by": "urn:globus:auth:identity:9a1b3c5e-0000-4000-8000-000000000001", "description": "This flow does some pretty cool stuff", "globus_auth_scope": "https://auth.globus.org/scopes/1a3b5c7e-0000-4000-8000-0000000000f1/flow_1a3b5c7e_0000_4000_8000_0000000000f1_user", "id": "1a3b5c7e-0000-4000-8000-0000000000f1", "keywords": ["cool"], "subtitle": "My Cool Subtitle", "title": "My Cool Flow", "updated_at": "2023-04-11T20:00:06.524930+00:00"}}`
	runShowDescRecord = `Run ID:           1a3b5c7e-0000-4000-8000-0000000000a1
Run Label:        My Cool Run
Run Tags:         cool, my
Status:           SUCCEEDED
Started At:       2023-04-11 15:01:18
Completed At:     2023-04-11 15:01:22
Flow ID:          1a3b5c7e-0000-4000-8000-0000000000f1
Flow Title:       My Cool Flow
Flow Subtitle:    My Cool Subtitle
Flow Description: This flow does some pretty cool stuff
Flow Keywords:    cool
Run Owner:        user1@globus.org
Run Managers:     9a1b3c5e-0000-4000-8000-000000000002
Run Monitors:     Globus Group (9a1b3c5e-0000-4000-8000-000000000003)
`

	twoHopRunDoc    = `{"run_id": "36ad9f9a-ad29-488f-beb4-c22ab729643a", "flow_id": "24bc4997-b483-4c25-a19c-64b0afc00743", "flow_title": "Multi Step Transfer", "flow_last_updated": "2020-09-01T17:59:20.711845+00:00", "start_time": "2020-09-12T15:00:20.711845+00:00", "status": "ACTIVE", "display_status": "ACTIVE", "details": {"code": "FlowStarting", "description": "The Flow is starting execution", "details": {"input": {"source_endpoint_id": "7e1b8ec7-a606-4c23-96c7-a2d930a3a55f", "source_path": "/path/to/the/source/dir", "staging_endpoint_id": "d5049dd6-ce9c-4f9e-853f-c25069f369f8", "staging_path": "/path/to/the/staging/dir", "destination_endpoint_id": "f3bd0daf-be5a-4df8-b53f-76b932113b7c", "destination_path": "/path/to/the/dest/dir"}}}, "run_owner": "urn:globus:auth:identity:b44bddda-d274-11e5-978a-9f15789a8150", "run_managers": ["urn:globus:auth:identity:7d6064ef-5368-473a-b15b-e99c3561aa9b"], "run_monitors": ["urn:globus:auth:identity:58cf49f4-06ea-4b76-934c-d5c9f6c3ea9d", "urn:globus:auth:identity:57088a17-d5cb-4cfa-871a-c5cce48f2aec"], "user_role": "run_owner", "label": "Transfer all of these files!", "tags": ["my-transfer-run", "jazz-fans"], "search": {"task_id": "20ba91a8-eb90-470a-9477-2ad68808b276"}}`
	twoHopRunRecord = `Run ID:       36ad9f9a-ad29-488f-beb4-c22ab729643a
Run Label:    Transfer all of these files!
Run Tags:     my-transfer-run, jazz-fans
Status:       ACTIVE
Started At:   2020-09-12 10:00:20
Completed At: None
Flow ID:      24bc4997-b483-4c25-a19c-64b0afc00743
Flow Title:   Multi Step Transfer
Run Owner:    flowowner@globus.org
Run Managers: manager@globus.org
Run Monitors: monitor@globus.org, 57088a17-d5cb-4cfa-871a-c5cce48f2aec
`
	twoHopRunJSON = `{
  "details": {
    "code": "FlowStarting",
    "description": "The Flow is starting execution",
    "details": {
      "input": {
        "destination_endpoint_id": "f3bd0daf-be5a-4df8-b53f-76b932113b7c",
        "destination_path": "/path/to/the/dest/dir",
        "source_endpoint_id": "7e1b8ec7-a606-4c23-96c7-a2d930a3a55f",
        "source_path": "/path/to/the/source/dir",
        "staging_endpoint_id": "d5049dd6-ce9c-4f9e-853f-c25069f369f8",
        "staging_path": "/path/to/the/staging/dir"
      }
    }
  },
  "display_status": "ACTIVE",
  "flow_id": "24bc4997-b483-4c25-a19c-64b0afc00743",
  "flow_last_updated": "2020-09-01T17:59:20.711845+00:00",
  "flow_title": "Multi Step Transfer",
  "label": "Transfer all of these files!",
  "run_id": "36ad9f9a-ad29-488f-beb4-c22ab729643a",
  "run_managers": [
    "urn:globus:auth:identity:7d6064ef-5368-473a-b15b-e99c3561aa9b"
  ],
  "run_monitors": [
    "urn:globus:auth:identity:58cf49f4-06ea-4b76-934c-d5c9f6c3ea9d",
    "urn:globus:auth:identity:57088a17-d5cb-4cfa-871a-c5cce48f2aec"
  ],
  "run_owner": "urn:globus:auth:identity:b44bddda-d274-11e5-978a-9f15789a8150",
  "search": {
    "task_id": "20ba91a8-eb90-470a-9477-2ad68808b276"
  },
  "start_time": "2020-09-12T15:00:20.711845+00:00",
  "status": "ACTIVE",
  "tags": [
    "my-transfer-run",
    "jazz-fans"
  ],
  "user_role": "run_owner"
}
`

	runCancelDoc    = `{"run_id": "36ad9f9a-ad29-488f-beb4-c22ab729643a", "flow_id": "24bc4997-b483-4c25-a19c-64b0afc00743", "flow_title": "Multi Step Transfer", "flow_last_updated": "2020-09-01T17:59:20.711845+00:00", "start_time": "2020-09-12T15:00:20.711845+00:00", "status": "FAILED", "display_status": "FAILED", "details": {"time": "2023-06-12T23:04:42.121000+00:00", "code": "FlowCanceled", "description": "The Flow Instance was canceled by the user", "details": {}}, "run_owner": "urn:globus:auth:identity:b44bddda-d274-11e5-978a-9f15789a8150", "run_managers": ["urn:globus:auth:identity:7d6064ef-5368-473a-b15b-e99c3561aa9b"], "run_monitors": ["urn:globus:auth:identity:58cf49f4-06ea-4b76-934c-d5c9f6c3ea9d", "urn:globus:auth:identity:57088a17-d5cb-4cfa-871a-c5cce48f2aec"], "user_role": "run_owner", "label": "Transfer all of these files!", "tags": ["my-transfer-run", "jazz-fans"], "search": {"task_id": "20ba91a8-eb90-470a-9477-2ad68808b276"}}`
	runCancelRecord = `Run ID:       36ad9f9a-ad29-488f-beb4-c22ab729643a
Run Label:    Transfer all of these files!
Run Tags:     my-transfer-run, jazz-fans
Status:       FAILED
Started At:   2020-09-12 10:00:20
Completed At: None
Flow ID:      24bc4997-b483-4c25-a19c-64b0afc00743
Flow Title:   Multi Step Transfer
Run Owner:    flowowner@globus.org
Run Managers: manager@globus.org
Run Monitors: monitor@globus.org, 57088a17-d5cb-4cfa-871a-c5cce48f2aec
`

	runDeleteDoc    = `{"run_id": "36ad9f9a-ad29-488f-beb4-c22ab729643a", "flow_id": "24bc4997-b483-4c25-a19c-64b0afc00743", "flow_title": "Multi Step Transfer", "flow_last_updated": "2020-09-01T17:59:20.711845+00:00", "start_time": "2020-09-12T15:00:20.711845+00:00", "status": "SUCCEEDED", "display_status": "SUCCEEDED", "details": {"code": "FlowSucceeded", "output": {}, "description": "The Flow run reached a successful completion state"}, "run_owner": "urn:globus:auth:identity:b44bddda-d274-11e5-978a-9f15789a8150", "run_managers": ["urn:globus:auth:identity:7d6064ef-5368-473a-b15b-e99c3561aa9b"], "run_monitors": ["urn:globus:auth:identity:58cf49f4-06ea-4b76-934c-d5c9f6c3ea9d", "urn:globus:auth:identity:57088a17-d5cb-4cfa-871a-c5cce48f2aec"], "user_role": "run_owner", "label": "Transfer all of these files!", "tags": ["my-transfer-run", "jazz-fans"], "search": {"task_id": "20ba91a8-eb90-470a-9477-2ad68808b276"}}`
	runDeleteRecord = `Run ID:       36ad9f9a-ad29-488f-beb4-c22ab729643a
Run Label:    Transfer all of these files!
Run Tags:     my-transfer-run, jazz-fans
Status:       SUCCEEDED
Started At:   2020-09-12 10:00:20
Completed At: None
Flow ID:      24bc4997-b483-4c25-a19c-64b0afc00743
Flow Title:   Multi Step Transfer
Run Owner:    flowowner@globus.org
Run Managers: manager@globus.org
Run Monitors: monitor@globus.org, 57088a17-d5cb-4cfa-871a-c5cce48f2aec
`
)

var dateCases = map[string]string{
	"2020-09-01T17:59:20.711845+00:00":    "2020-09-01 12:59:20",
	"2023-01-15T06:30:00Z":                "2023-01-15 00:30:00",
	"2023-03-12T08:30:00+00:00":           "2023-03-12 03:30:00",
	"2023-07-04T12:00:00.5-04:00":         "2023-07-04 11:00:00",
	"2023-07-04 12:00:00":                 "2023-07-04 12:00:00",
	"2023-07-04T12:00":                    "2023-07-04 12:00:00",
	"2023-07-04T12":                       "2023-07-04 12:00:00",
	"2023-07-04t12:00":                    "2023-07-04 12:00:00",
	"2023-07-04\u00e912:00":               "2023-07-04 12:00:00",
	"20230704T120000+0530":                "2023-07-04 01:30:00",
	"2023-07-04T24:00:00+00:00":           "2023-07-04 19:00:00",
	"2023-12-31T24:00:00":                 "2024-01-01 00:00:00",
	"2023-07-04T12:00:00,123456789+01:00": "2023-07-04 06:00:00",
	"2023-07-04T12:00:00.1234567Z":        "2023-07-04 07:00:00",
	"2023-07-04T12:00:00-05":              "2023-07-04 12:00:00",
	"2023-07-04T12:00:00+0000":            "2023-07-04 07:00:00",
	"2023-07-04T12:00:00+05:30:15":        "2023-07-04 01:29:45",
	"2023-07-04T12:00:00+05:30:15.5":      "2023-07-04 01:29:44",
	"2023-07-04T1200":                     "2023-07-04 12:00:00",
	"2023-07-04":                          "2023-07-04",
	"20230704":                            "2023-07-04",
	"2023070412":                          "2023-07-04",
	"0099-07-04T12:00:00":                 "0099-07-04 12:00:00",
	"2023-W27-2":                          "2023-07-04",
	"2023W272":                            "2023-07-04",
	"2023-W27":                            "2023-07-03",
	"2023W27":                             "2023-07-03",
	"2020-W53-1":                          "2020-12-28",
	"2023-W27-2T12:00":                    "2023-07-04 12:00:00",
	"2023W27T1200":                        "2023-07-03 12:00:00",
	"2023-W27T12":                         "2023-07-03 12:00:00",
	"2023-W27-12:00":                      "2023-07-03 12:00:00",
	"2023-W53-1":                          "2023-W53-1",
	"2023-07-04T":                         "2023-07-04T",
	"2023-07-04T1":                        "2023-07-04T1",
	"2023-07-0412:00":                     "2023-07-0412:00",
	"2023-13-01":                          "2023-13-01",
	"2023-02-29T00:00:00Z":                "2023-02-29T00:00:00Z",
	"2023-07-04T12:00:00+25:00":           "2023-07-04T12:00:00+25:00",
	"2023-07-04T12:00:00.+00:00":          "2023-07-04T12:00:00.+00:00",
	"2023-07-04T12:0000":                  "2023-07-04T12:0000",
	"2023-07-04T12:00:00Z+01:00":          "2023-07-04T12:00:00Z+01:00",
	"2023-07-04T12:30:00+":                "2023-07-04T12:30:00+",
	"2023-07-04T24:30:00":                 "2023-07-04T24:30:00",
	"not a date":                          "not a date",
	"":                                    "",
}
