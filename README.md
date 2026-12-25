# `blood-hcl`

`blood-hcl` is an implementation in Blood of the [HashiCorp Configuration Language](https://github.com/hashicorp/hcl) (HCL) and of [cty](https://github.com/zclconf/go-cty), the type system that HCL uses.

The work is at an early stage. Only the number type of `cty` exists. See [the design](docs/design.md) for the plan.

`blood-hcl` is an independent project, not affiliated with or endorsed by HashiCorp or IBM.

## Differences from the Go libraries

### Numbers

- The remainder of a division treats every infinity in the same way. Go accepts only its own `PositiveInfinity` and `NegativeInfinity` objects, and panics for an infinity that comes from text or from arithmetic.
- An operation without a numeric result, such as infinity minus infinity, gives an error. Go panics.
- The conversion of a number to text gives an error if the text has more than about 1,300,000 digits. Go tries to make the text, which can take a very long time.
- For a number with more than 100,000 digits, only the first 100,000 digits and whether the rest are zero affect the result. The last bit of the result can differ from Go for text that is written for this purpose.

## License

The license is the Mozilla Public License, version 2.0. See [LICENSE](LICENSE). Some code is derived from other projects. See [NOTICE](NOTICE).
