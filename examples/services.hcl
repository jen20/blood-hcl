domain = "example.org"

service "web" {
  image = "nginx:1.27"
  tags  = ["public", "http"]
}

service "db" {
  image = "postgres:17"
  port  = 5432
}
