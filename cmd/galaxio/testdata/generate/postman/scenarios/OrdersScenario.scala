package com.example.perf.scenarios

import io.gatling.core.Predef._
import io.gatling.core.structure.{ChainBuilder, ScenarioBuilder}
import com.example.perf.cases._
import com.example.perf.feeders._

object OrdersScenario {
  def apply(): ScenarioBuilder = new OrdersScenario().scn
}

class OrdersScenario {

  val chain: ChainBuilder = feed(OrdersFeeder.orders)
    .exec(OrdersActions.createOrder)
    .exec(OrdersActions.getOrder)

  val scn: ScenarioBuilder = scenario("Orders Scenario")
    .exec(AuthActions.authorize)
    .exec(chain)

}
