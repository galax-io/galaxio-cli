package com.example.perf.scenarios

import io.gatling.core.Predef._
import io.gatling.core.structure.ScenarioBuilder
import com.example.perf.cases._

object DefaultScenario {
  def apply(): ScenarioBuilder = new DefaultScenario().scn
}

class DefaultScenario {

  val scn: ScenarioBuilder = scenario("Default Scenario")
    .exec(DefaultActions.healthCheck)

}
