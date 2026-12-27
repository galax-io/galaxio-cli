package com.example.perf.scenarios

import io.gatling.core.Predef._
import io.gatling.core.structure.ScenarioBuilder
import com.example.perf.cases._

object OrdersScenario {
  def apply(): ScenarioBuilder = new OrdersScenario().scn
}

class OrdersScenario {

  val scn: ScenarioBuilder = scenario("Orders Scenario")
    .exec(OrdersActions.createOrder)
    .exec(OrdersActions.getOrder)

}
