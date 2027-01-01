package org.example.cases

import io.gatling.http.Predef._
import io.gatling.core.Predef._

object OrdersActions {

  val list = http("GET /orders")
    .get("/orders")
    .queryParam("token", "#{listToken}")
    .header("Authorization", "Token #{token}")

  val inherited = http("GET /orders/all")
    .get("/orders/all")
    .header("Authorization", "Bearer #{accessToken}")

  val create = http("POST /orders")
    .post("/orders")
    .basicAuth("#{basicUsername}", "#{basicPassword}")
    .body(ElFileBody("bodies/create.json"))
    .asJson

  val byKey = http("GET /orders/key")
    .get("/orders/key")
    .header("X-Key", "#{jwt}")
    .header("Cookie", "theme=#{theme}")

  val byQueryKey = http("GET /orders/query")
    .get("/orders/query")
    .queryParam("page", "#{page}")
    .queryParam("api_key", "#{apiKey}")

}
