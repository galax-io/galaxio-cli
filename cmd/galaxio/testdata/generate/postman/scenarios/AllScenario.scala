package com.example.perf.scenarios

import io.gatling.core.Predef._
import io.gatling.core.structure.ScenarioBuilder

object AllScenario {
  def apply(): ScenarioBuilder = new AllScenario().scn
}

class AllScenario {

  val scn: ScenarioBuilder = scenario("All Scenario")
    .exec(new OrdersScenario().chain)
    .exec(new DefaultScenario().chain)

}
