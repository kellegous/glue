fn main() -> Result<(), Box<dyn std::error::Error>> {
    // Use the same source as the Go client and server, rather than maintaining
    // a second copy of the wire contract.
    connectrpc_build::Config::new()
        .files(&["../../logging/yarder/yarder.proto"])
        .includes(&["../.."])
        .gate_client_feature(false)
        .include_file("_connectrpc.rs")
        .compile()?;
    Ok(())
}
