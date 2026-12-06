use connectrpc::{Interceptor, unary_interceptor};

use crate::{Metrics, rpc_metrics::Observation};

impl Metrics {
    /// Returns a unary interceptor to install with `ConnectRpcService::with_interceptor`.
    pub fn for_connectrpc(&self) -> impl Interceptor + use<> {
        let metrics = self.clone();
        unary_interceptor(move |request, next| {
            let method = request.ctx.spec().map_or("unknown", |spec| spec.procedure);
            let mut observation = Observation::new(metrics.clone(), method, request.ctx.headers());
            Box::pin(async move {
                let result = next.run(request).await;
                observation.finish(result.as_ref().err().map_or("ok", |err| err.code.as_str()));
                result
            })
        })
    }
}
