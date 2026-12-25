variable "network" {
  type = object({
    name    = string
    ranges  = optional(list(string), ["10.0.0.0/8"])
    tags    = optional(map(string), {})
    peers   = optional(set(object({ id = number, name = optional(string, "none") })), [])
    options = optional(tuple([bool, any]))
  })
  default     = null
  description = "A network.\nIt has \"peers\" and a tab:\t\u00e9\U0001F600"
}

resource "network" "main" {
  count = n > 1 && !b || n == 42 ? length(var.network.peers) : 0
  name  = trimspace(lower("Main-${n}"))
  rules = concat([{ port = 22 }], [for p in range(3) : { port = p, open = contains(l, "a") }])

  dynamic "rule" {
    for_each = { ssh = 22, web = 80 }
    iterator = it
    labels   = [it.key]
    content {
      port = it.value
      note = "${it.key} is ${it.value >= 80 ? "public" : "private"}"
    }
  }

  lifecycle {
    ignore_changes = [tags["owner"], rules[0].port, rules.*.open]
  }
}

output "all" {
  value = jsonencode({ ids = resource.network.main[*].id, at = formatdate("YYYY-MM-DD", "2024-02-29T12:30:45Z") })
}
