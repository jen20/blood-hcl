# The services of one team. Comments of each kind are in this file.
name    = "shop"
version = 3
zones   = ["a", "b", "c"]
limits  = { cpu = 0.5, "memory" = 512, (s) = null }

// A block with labels, and blocks in it.
service "web" "public" {
  image    = "registry.example.com/web:${version}" /* the newest */
  replicas = b ? 3 : 1
  command  = ["serve", "--port", format("%05d", 8080)]
  ports    = [for i, p in [80, 443] : p + i if p != 0]
  owners   = { for k, v in m : upper(k) => v... }

  environment = {
    LOG_LEVEL = "info"
    GREETING  = "Grüße, ${o.a}! 👋🏽"
    names     = join(",", l[*])
    first     = o.b[0]
    last      = l.1
  }

  check "http" {
    path     = "/health"
    interval = "10s"
    timeout  = -1.5e-2
  }
  check "tcp" { port = 80 }

  startup = <<-SCRIPT
    #!/bin/sh
    %{ for x in l ~}
    echo "${x}"
    %{ endfor ~}
    %{ if b }exec web%{ else }exit 1%{ endif }
  SCRIPT
}

service "worker" {
  image    = try(o.missing, "registry.example.com/worker")
  replicas = (1 + 2) * 3 % 4 - 1
  secret   = "key-${secret}"
  plan     = <<EOT
literal $${text} and %%{ more }
EOT
}

function "greet" {
  params         = [who, greeting]
  variadic_param = rest
  result         = "${greeting}, ${who} and ${length(rest)} more"
}
