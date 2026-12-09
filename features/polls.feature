Feature: The offline Telegram stand carries a bot's polls
  Scenario: A bot receives a person's visible vote
    Given a bot has sent a poll about meeting day
    When the person votes for Friday
    Then the bot receives the vote and the chat shows one vote for Friday
