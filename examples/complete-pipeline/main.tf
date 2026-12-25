terraform {
  required_providers {
    isomerica = {
      source  = "dnoe/isomerica"
      version = "~> 0.1"
    }
  }
}

# Configure a single unified iso_suite_* API key via ISOMERICA_SUITE_API_KEY
# (or override individual service keys such as cargohook_api_key).
provider "isomerica" {}

data "isomerica_suite_status" "pipeline" {
  service = "sievehook"
}

resource "isomerica_sievehook_route" "edge" {
  name              = "stripe-edge-filter"
  target_url        = "https://api.example.com/webhooks/filtered"
  auth_mode         = "hmac_stripe"
  mode              = "filter_out"
  dedupe_jsonpath   = "$.id"
  dedupe_window_sec = 300
}

resource "isomerica_maphook_dictionary" "uom" {
  name        = "uom_crosswalk"
  description = "Unit-of-measure crosswalk"
  entries = {
    EA = "EACH"
    BX = "BOX"
  }
}

resource "isomerica_maphook_route" "erp_map" {
  name             = "orders-to-erp"
  auth_mode        = "hmac_hook"
  unmapped_policy  = "reject_422"
  unmatched_policy = "drop_200"
  program_json     = jsonencode({ version = 1, rules = [] })
}

resource "isomerica_spoolhook_queue" "erp_spool" {
  name              = "erp-fifo"
  mode              = "push"
  target_url        = "https://erp.example.com/ingest"
  ordering_jsonpath = "$.order_id"
  max_concurrency   = 4
  rate_per_sec      = 25
}

resource "isomerica_joinhook_barrier" "three_way" {
  name           = "po-gr-invoice"
  exception_hold = true
  spec_json      = jsonencode({ slots = ["po", "gr", "invoice"] })
}

resource "isomerica_spend_cap" "sievehook_cap" {
  service              = "sievehook"
  hard_spend_cap_cents = 10000
  alert_webhook_url    = "https://ops.example.com/spend-alert"
}

output "suite_id" {
  value = data.isomerica_suite_status.pipeline.suite_id
}
